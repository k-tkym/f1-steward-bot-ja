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

		summary, err := ai.AnalyzeDocument(ctx, geminiKey, doc.URL)
		if err != nil {
			log.Printf("ERROR: failed to analyze document %s: %v\n", doc.URL, err)
			continue
		}

		// --- 1枚目：ヘッドライン（結論） ---
		titlePart := fmt.Sprintf("【FIA 判決速報】\n📄 %s\n\n", doc.Title)
		hashtagPart := "\n#f1jp"
		// 結論（判決）を優先
		decisionText := fmt.Sprintf("⚖️ 判決: %s\n🏎️ 事実: %s", summary.Decision, summary.Facts)
		
		availableForTweet1 := 140 - (len([]rune(titlePart)) + len([]rune(hashtagPart)))
		if len([]rune(decisionText)) > availableForTweet1 {
			if availableForTweet1 <= 0 {
				decisionText = ""
			} else if availableForTweet1 < 3 {
				decisionText = string([]rune(decisionText)[:availableForTweet1])
			} else {
				decisionText = string([]rune(decisionText)[:availableForTweet1-3]) + "..."
			}
		}
		tweet1 := fmt.Sprintf("%s%s%s", titlePart, decisionText, hashtagPart)
		
		var threads []string
		threads = append(threads, tweet1)

		// --- 2枚目：理由と背景 ---
		reasoningArr := summary.GetReasoning()
		if len(reasoningArr) > 0 {
			bodyPrefix := "【判決の理由】\n"
			reasoningStr := "- " + strings.Join(reasoningArr, "\n- ")
			
			availableForTweet2 := 140 - len([]rune(bodyPrefix))
			if len([]rune(reasoningStr)) > availableForTweet2 {
				if availableForTweet2 <= 0 {
					reasoningStr = ""
				} else if availableForTweet2 < 3 {
					reasoningStr = string([]rune(reasoningStr)[:availableForTweet2])
				} else {
					reasoningStr = string([]rune(reasoningStr)[:availableForTweet2-3]) + "..."
				}
			}
			tweet2 := fmt.Sprintf("%s%s", bodyPrefix, reasoningStr)
			threads = append(threads, tweet2)
		}

		// --- 3枚目：詳細データとリンク ---
		if summary.Regulation != "" || summary.PenaltyPoints != "" || doc.URL != "" {
			bodyPrefix := "【詳細データ】\n"
			metaParts := []string{}
			if summary.Regulation != "" {
				metaParts = append(metaParts, fmt.Sprintf("📑 違反規定: %s", summary.Regulation))
			}
			if summary.PenaltyPoints != "" {
				metaParts = append(metaParts, fmt.Sprintf("💳 Pポイント: %s", summary.PenaltyPoints))
			}
			metaStr := strings.Join(metaParts, "\n")
			
			linkPrefix := "\n\n📄 PDFリンク: "
			linkPart := ""
			fixedUsedRunes := len([]rune(bodyPrefix))
			if doc.URL != "" {
				linkPart = linkPrefix + doc.URL
				fixedUsedRunes += len([]rune(linkPrefix)) + 23 // t.co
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

			tweet3 := fmt.Sprintf("%s%s%s", bodyPrefix, metaStr, linkPart)
			threads = append(threads, tweet3)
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
