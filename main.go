package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"os"
	"strings"
	"time"

	"github.com/k-tkym/f1-steward-bot-ja/ai"
	"github.com/k-tkym/f1-steward-bot-ja/scraper"
	"github.com/k-tkym/f1-steward-bot-ja/state"
	"github.com/k-tkym/f1-steward-bot-ja/twitter"
)

func init() {
	rand.Seed(time.Now().UnixNano())
}

const (
	FIADocumentsURL = "https://www.fia.com/documents/championships/fia-formula-one-world-championship-14"
	StateFile       = "state.json"
)

func main() {
	geminiKey := os.Getenv("GEMINI_API_KEY")
	twConfig := twitter.Config{
		ConsumerKey:       os.Getenv("X_CONSUMER_KEY"),
		ConsumerSecret:    os.Getenv("X_CONSUMER_SECRET"),
		AccessToken:       os.Getenv("X_ACCESS_TOKEN"),
		AccessTokenSecret: os.Getenv("X_ACCESS_TOKEN_SECRET"),
	}

	if geminiKey == "" {
		log.Println("WARNING: GEMINI_API_KEY is not set.")
	}

	st, err := state.LoadState(StateFile)
	if err != nil {
		log.Fatalf("failed to load state: %v", err)
	}

	log.Printf("Fetching documents from %s\n", FIADocumentsURL)
	docs, err := scraper.FetchDocuments(FIADocumentsURL)
	if err != nil {
		var forbiddenErr *scraper.ErrForbidden
		if errors.As(err, &forbiddenErr) {
			log.Printf("FIA website returned 403 Forbidden. Skipping this run: %v\n", err)
			return // 正常終了
		}
		log.Fatalf("failed to fetch documents: %v", err)
	}
	
	// リストは新しいドキュメントが先頭に来るので、古い順に処理するためにリバースする
	for i := len(docs)/2 - 1; i >= 0; i-- {
		opp := len(docs) - 1 - i
		docs[i], docs[opp] = docs[opp], docs[i]
	}

	// 複数のAPIキーをパース
	var geminiKeys []string
	if geminiKey != "" {
		for _, k := range strings.Split(geminiKey, ",") {
			if trimmed := strings.TrimSpace(k); trimmed != "" {
				geminiKeys = append(geminiKeys, trimmed)
			}
		}
	}

	if len(geminiKeys) == 0 {
		log.Println("WARNING: No valid GEMINI_API_KEY(S) found.")
	}

	twClient := twitter.NewClient(twConfig)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	hasUpdates := false
	keyIndex := 0

	for _, doc := range docs {
		if st.IsProcessed(doc.URL) {
			continue
		}

		log.Printf("Processing new document: %s\n", doc.Title)

		if len(geminiKeys) == 0 || twConfig.ConsumerKey == "" {
			log.Printf("Skipping posting due to missing credentials. URL: %s", doc.URL)
			st.MarkProcessed(doc.URL)
			hasUpdates = true
			continue
		}

		// API キーをローテーション
		currentKey := geminiKeys[keyIndex%len(geminiKeys)]
		keyIndex++

		// API のレート制限を考慮して待機（キーが複数あるので少し短縮可能だが、安全のため20秒程度は確保）
		log.Printf("Analyzing document using key %s...\n", currentKey[:8]+"...")
		if hasUpdates {
			time.Sleep(20 * time.Second)
		}

		summary, err := ai.AnalyzeDocument(ctx, currentKey, doc.URL)
		if err != nil {
			log.Printf("ERROR: failed to analyze document %s: %v\n", doc.URL, err)
			continue
		}

		// --- 投稿内容の構成 ---
		titlePart := fmt.Sprintf("【FIA Documents】\n📄 %s\n\n", doc.Title)
		hashtagPart := "\n#f1jp"
		
		categoryEmoji := "📑"
		if strings.Contains(summary.Category, "裁定") || strings.Contains(summary.Category, "ペナルティ") {
			categoryEmoji = "⚖️"
		} else if strings.Contains(summary.Category, "結果") || strings.Contains(summary.Category, "タイム") || strings.Contains(summary.Category, "グリッド") {
			categoryEmoji = "⏱️"
		}

		headlineText := fmt.Sprintf("%s [%s]\n%s", categoryEmoji, summary.Category, summary.Headline)
		availableForTweet1 := 140 - (len([]rune(titlePart)) + len([]rune(hashtagPart)))
		if len([]rune(headlineText)) > availableForTweet1 {
			if availableForTweet1 <= 0 {
				headlineText = ""
			} else if availableForTweet1 < 3 {
				headlineText = string([]rune(headlineText)[:availableForTweet1])
			} else {
				headlineText = string([]rune(headlineText)[:availableForTweet1-3]) + "..."
			}
		}
		tweet1 := fmt.Sprintf("%s%s%s", titlePart, headlineText, hashtagPart)
		
		var threads []string
		threads = append(threads, tweet1)

		// --- 要点と詳細（動的分割） ---
		keyPointsArr := summary.GetKeyPoints()
		if len(keyPointsArr) > 0 {
			bodyPrefix := "【要点・詳細】\n"
			currentTweetBody := bodyPrefix
			
			for i, point := range keyPointsArr {
				pointLine := fmt.Sprintf("- %s\n", point)
				// 新しい行を追加しても制限（140文字）を超えないかチェック
				// 余裕を見て130文字程度で分割
				if len([]rune(currentTweetBody+pointLine)) > 130 {
					// 現在のバッファを投稿用に追加
					threads = append(threads, strings.TrimSpace(currentTweetBody))
					// 次のツイートの準備
					currentTweetBody = "【要点・続き】\n" + pointLine
				} else {
					currentTweetBody += pointLine
				}

				// 最後の要素の場合、残りを追加
				if i == len(keyPointsArr)-1 {
					threads = append(threads, strings.TrimSpace(currentTweetBody))
				}
			}
		}

		// --- 補足とリンク（動的分割） ---
		if summary.ExtraInfo != "" || doc.URL != "" {
			bodyPrefix := "【補足データ】\n"
			metaStr := ""
			if summary.ExtraInfo != "" {
				metaStr = fmt.Sprintf("📌 %s", summary.ExtraInfo)
			}
			
			linkPart := ""
			if doc.URL != "" {
				linkPart = "\n\n📄 PDFリンク: " + doc.URL
			}

			fullMetaContent := bodyPrefix + metaStr + linkPart
			// リンク(23文字換算)を除いたテキスト部分が長い場合は分割
			// ※ここでは簡略化のため、全体が長い場合に分割する
			if len([]rune(fullMetaContent)) > 135 {
				// 前半（テキスト）
				tweet3 := bodyPrefix + metaStr
				if len([]rune(tweet3)) > 135 {
					tweet3 = string([]rune(tweet3)[:132]) + "..."
				}
				threads = append(threads, tweet3)
				// 後半（リンクのみ）
				if doc.URL != "" {
					threads = append(threads, "【公式ソース】\n📄 PDF: "+doc.URL)
				}
			} else if fullMetaContent != bodyPrefix {
				threads = append(threads, fullMetaContent)
			}
		}

		log.Printf("Posting thread (%d tweets) for %s...\n", len(threads), doc.Title)
		if _, err := twClient.PostThread(threads); err != nil {
			log.Printf("ERROR: failed to post thread for %s: %v\n", doc.URL, err)
			continue
		}

		st.MarkProcessed(doc.URL)
		hasUpdates = true
	}

	if hasUpdates {
		if err := st.Save(StateFile); err != nil {
			log.Fatalf("failed to save state: %v", err)
		}
		log.Println("State saved.")
	} else {
		log.Println("No new documents found.")
	}
}
