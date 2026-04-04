package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/k-tkym/f1-steward-bot-ja/ai"
	"github.com/k-tkym/f1-steward-bot-ja/scraper"
	"github.com/k-tkym/f1-steward-bot-ja/state"
	"github.com/k-tkym/f1-steward-bot-ja/twitter"
)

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

		// 140文字制限（厳守）のシングルツイートを作成
		// XのURLカウント（常に23文字）を考慮し、余裕を持って135文字相当に調整
		header := fmt.Sprintf("【FIA Documents 新着】\n📄 %s\n\n", doc.Title)
		hashtag := "\n#f1jp"
		urlLabel := "\nリンク: " // URLは別途計算

		// 残り利用可能な文字数を計算（URLを23文字と仮定）
		// 140 - (header長) - (hashtag長) - (urlLabel長) - 23(URL本体)
		usedLen := len([]rune(header)) + len([]rune(hashtag)) + len([]rune(urlLabel)) + 23
		availableForSummary := 140 - usedLen
		
		summaryText := summary.Conclusion
		if len([]rune(summaryText)) > availableForSummary {
			summaryText = string([]rune(summaryText)[:availableForSummary-3]) + "..."
		}

		finalTweet := fmt.Sprintf("%s%s%s%s%s", header, summaryText, urlLabel, doc.URL, hashtag)
		
		log.Printf("Tweet content: %s\n", finalTweet)
		log.Printf("Calculated length (for X): %d characters\n", len([]rune(header))+len([]rune(summaryText))+len([]rune(urlLabel))+23+len([]rune(hashtag)))

		// スレッドではなく、シンプルな単一ツイートとして投稿
		_, err = twClient.PostTweet(finalTweet, "")
		if err != nil {
			log.Printf("ERROR: failed to post tweet for %s: %v\n", doc.URL, err)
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
