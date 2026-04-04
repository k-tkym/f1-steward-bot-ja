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

	twClient := twitter.NewClient(twConfig)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	hasUpdates := false
	for _, doc := range docs {
		if st.IsProcessed(doc.URL) {
			continue
		}

		log.Printf("Processing new document: %s\n", doc.Title)

		if geminiKey == "" || twConfig.ConsumerKey == "" {
			log.Printf("Skipping posting due to missing credentials. URL: %s", doc.URL)
			// dry run時や初回実行時は過去ドキュメントをすべて処理済みにするため、URLだけ記録する
			st.MarkProcessed(doc.URL)
			hasUpdates = true
			continue
		}

		// API のレート制限（15RPM）を考慮して5秒待機
		time.Sleep(5 * time.Second)
		summary, err := ai.AnalyzeDocument(ctx, geminiKey, doc.URL)
		if err != nil {
			log.Printf("ERROR: failed to analyze document %s: %v\n", doc.URL, err)
			continue
		}

		// --- 1枚目：ヘッドライン（結論やハイライト） ---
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

		// --- 2枚目：要点（箇条書き） ---
		keyPointsArr := summary.GetKeyPoints()
		if len(keyPointsArr) > 0 {
			bodyPrefix := "【要点・詳細】\n"
			keyPointsStr := "- " + strings.Join(keyPointsArr, "\n- ")
			
			availableForTweet2 := 140 - len([]rune(bodyPrefix))
			if len([]rune(keyPointsStr)) > availableForTweet2 {
				if availableForTweet2 <= 0 {
					keyPointsStr = ""
				} else if availableForTweet2 < 3 {
					keyPointsStr = string([]rune(keyPointsStr)[:availableForTweet2])
				} else {
					keyPointsStr = string([]rune(keyPointsStr)[:availableForTweet2-3]) + "..."
				}
			}
			tweet2 := fmt.Sprintf("%s%s", bodyPrefix, keyPointsStr)
			threads = append(threads, tweet2)
		}

		// --- 3枚目：補足データとリンク ---
		if summary.ExtraInfo != "" || doc.URL != "" {
			bodyPrefix := "【補足データ】\n"
			metaStr := ""
			if summary.ExtraInfo != "" {
				metaStr = fmt.Sprintf("📌 %s", summary.ExtraInfo)
			}
			
			linkPrefix := "\n\n📄 PDFリンク: "
			linkPart := ""
			fixedUsedRunes := len([]rune(bodyPrefix))
			if doc.URL != "" {
				linkPart = linkPrefix + doc.URL
				fixedUsedRunes += len([]rune(linkPrefix)) + 23 // t.coのURL文字数換算
			}

			availableForMeta := 140 - fixedUsedRunes
			if len([]rune(metaStr)) > availableForMeta {
				if availableForMeta <= 0 {
					metaStr = ""
				} else if availableForMeta < 3 {
					metaStr = string([]rune(metaStr)[:availableForMeta])
				} else {
					metaStr = string([]rune(metaStr)[:availableForMeta-3]) + "..."
				}
			}

			// metaStrもdoc.URLも空なら3枚目は不要
			if metaStr != "" || linkPart != "" {
				tweet3 := fmt.Sprintf("%s%s%s", bodyPrefix, metaStr, linkPart)
				threads = append(threads, tweet3)
			}
		}

		log.Printf("Attempting to post thread with %d tweets...\n", len(threads))
		postedIDs, err := twClient.PostThread(threads)
		if err != nil {
			log.Printf("ERROR: failed to post thread for %s: %+v\n", doc.URL, err)
			log.Printf("Successfully posted IDs before failure: %v\n", postedIDs)
			continue
		}

		st.MarkProcessed(doc.URL)
		hasUpdates = true
		log.Printf("Successfully processed and posted: %s\n", doc.Title)
		
		// Gemini APIのレートリミットを避けるために長めに待機
		time.Sleep(35 * time.Second)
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
