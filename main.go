package main

import (
	"context"
	"encoding/json"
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

		// スレッド投稿モードに戻してエラーを追跡する
		// 1枚目（親）の文字数制限チェック
		titlePart := fmt.Sprintf("【FIA Documents 新着】\n📄 %s\n\n", doc.Title)
		hashtagPart := "\n#f1jp"
		availableForConclusion := 140 - (len([]rune(titlePart)) + len([]rune(hashtagPart)))
		
		conclusionText := summary.Conclusion
		if len([]rune(conclusionText)) > availableForConclusion {
			conclusionText = string([]rune(conclusionText)[:availableForConclusion-3]) + "..."
		}
		tweet1 := fmt.Sprintf("%s%s%s", titlePart, conclusionText, hashtagPart)
		
		var threads []string
		threads = append(threads, tweet1)

		var detailsStr string
		var detailsArr []string
		if err := json.Unmarshal(summary.Details, &detailsStr); err == nil {
			// 文字列だった場合
		} else if err := json.Unmarshal(summary.Details, &detailsArr); err == nil {
			detailsStr = "- " + strings.Join(detailsArr, "\n- ") // 配列だった場合
		} else {
			log.Printf("failed to unmarshal summary details for %s: %v; raw details: %s", doc.URL, err, string(summary.Details))
			detailsStr = string(summary.Details)
		}

		if detailsStr != "" || doc.URL != "" {
			// 詳細とリンクはここにまとめる（140文字制限を考慮）
			bodyPrefix := "【詳細/リンク】\n"
			linkPrefix := "\n\n📄 PDF: "
			linkPart := ""

			usedRunes := len([]rune(bodyPrefix))
			if doc.URL != "" {
				linkPart = linkPrefix + doc.URL
				// URLは投稿時に t.co により常に 23 文字として扱われる
				usedRunes += len([]rune(linkPrefix)) + 23
			}

			availableForDetails := 140 - usedRunes
			if len([]rune(detailsStr)) > availableForDetails {
				if availableForDetails <= 0 {
					detailsStr = ""
				} else if availableForDetails < 3 {
					detailsStr = string([]rune(detailsStr)[:availableForDetails])
				} else {
					detailsStr = string([]rune(detailsStr)[:availableForDetails-3]) + "..."
				}
			}

			tweet2 := fmt.Sprintf("%s%s%s", bodyPrefix, detailsStr, linkPart)
			threads = append(threads, tweet2)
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
