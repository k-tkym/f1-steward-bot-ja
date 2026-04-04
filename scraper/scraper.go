package scraper

import (
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

type Document struct {
	Title string
	URL   string
}

type ErrForbidden struct {
	StatusCode int
	Status     string
}

func (e *ErrForbidden) Error() string {
	return fmt.Sprintf("status code error: %d %s", e.StatusCode, e.Status)
}

// FetchDocuments fetches the decision documents from the given FIA championship URL
func FetchDocuments(targetURL string) ([]Document, error) {
	resp, err := http.Get(targetURL)
	if err != nil {
		return nil, fmt.Errorf("http get error: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden {
		return nil, &ErrForbidden{StatusCode: resp.StatusCode, Status: resp.Status}
	}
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

			// ファイル名部分にスペース等が含まれている場合を考慮しURLエンコードする
			dir, file := path.Split(href)
			encodedFile := url.PathEscape(file)
			encodedHref := dir + encodedFile

			fullURL := encodedHref
			if strings.HasPrefix(encodedHref, "/") {
				fullURL = "https://www.fia.com" + encodedHref
			}

			documents = append(documents, Document{
				Title: title,
				URL:   fullURL,
			})
		}
	})

	return documents, nil
}
