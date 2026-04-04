package scraper

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

type Document struct {
	Title string
	URL   string
}

// FetchDocuments fetches the decision documents from the given FIA championship URL
func FetchDocuments(url string) ([]Document, error) {
	resp, err := http.Get(url)
	if err != nil {
		return nil, fmt.Errorf("http get error: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status code error: %d %s", resp.StatusCode, resp.Status)
	}

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("error parsing html: %w", err)
	}

	var documents []Document
	doc.Find("li.document-row a").Each(func(i int, s *goquery.Selection) {
		href, exists := s.Attr("href")
		if exists && strings.HasSuffix(href, ".pdf") {
			// .title クラスを持つdivの中からテキストを抽出
			title := strings.TrimSpace(s.Find(".title").Text())
			if title == "" {
				// フォールバック: div.titleが存在しない場合はaタグ直下のテキストを採用
				title = strings.TrimSpace(s.Text())
				title = strings.Split(title, "\n")[0] // 先頭行のみ採用
				title = strings.TrimSpace(title)
			}
			
			fullURL := href
			if strings.HasPrefix(href, "/") {
				fullURL = "https://www.fia.com" + href
			}

			documents = append(documents, Document{
				Title: title,
				URL:   fullURL,
			})
		}
	})

	return documents, nil
}
