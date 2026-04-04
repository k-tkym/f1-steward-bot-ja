package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/google/generative-ai-go/genai"
	"google.golang.org/api/option"
)

type Summary struct {
	Category      string          `json:"category"`   // ドキュメントの種類
	Headline      string          `json:"headline"`   // 主要な通知内容
	KeyPointsRaw  json.RawMessage `json:"key_points"` // 詳細な要点（JSONそのまま）
	ExtraInfo     string          `json:"extra_info"` // 補足データ
}

// GetKeyPoints は、KeyPointsを []string に正規化して返します。
func (s *Summary) GetKeyPoints() []string {
	var arr []string
	if err := json.Unmarshal(s.KeyPointsRaw, &arr); err == nil {
		return arr
	}
	var str string
	if err := json.Unmarshal(s.KeyPointsRaw, &str); err == nil {
		return []string{str}
	}
	return nil
}

func AnalyzeDocument(ctx context.Context, apiKey string, pdfURL string) (*Summary, error) {
	// PDFをダウンロード
	resp, err := http.Get(pdfURL)
	if err != nil {
		return nil, fmt.Errorf("failed to download pdf: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to download pdf, status: %d", resp.StatusCode)
	}

	pdfData, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read pdf body: %w", err)
	}

	// Gemini APIを準備
	client, err := genai.NewClient(ctx, option.WithAPIKey(apiKey))
	if err != nil {
		return nil, fmt.Errorf("failed to create gemini client: %w", err)
	}
	defer client.Close()

	model := client.GenerativeModel("gemini-2.5-flash-lite")
	model.ResponseMIMEType = "application/json"
	
	prompt := `
あなたはF1の専門的なアシスタントです。提供されたFIAの公式ドキュメント（PDF）を読み取り、以下のJSONフォーマットに従って日本語で要約を出力してください。
裁定やペナルティのドキュメントに限らず、セッション結果（タイムシート、スターティンググリッドなど）や技術レポート、レースディレクターの手記など、あらゆる種類に対応してください。
X（Twitter）にスレッド形式で投稿するためのデータとして使われます。

{
  "category": "ドキュメントの種類を短く（例：スチュワード裁定、FP1結果、技術レポート、公式通知など）。20文字以内。",
  "headline": "1枚目のツイート用の主要な内容（結論やトップニュース）。40文字以内。",
  "key_points": ["2枚目以降で伝えるべき詳細内容の箇条書き（3〜5個程度）。セッション結果ならトップ3とタイム、裁定なら事実と処罰の理由など。"],
  "extra_info": "注目すべきデータ（ペナルティポイント、関連規則、天候、その他特記事項など）。なければ空文字。"
}
`
	// Document Blob
	pdfBlob := genai.Blob{
		MIMEType: "application/pdf",
		Data:     pdfData,
	}

	res, err := model.GenerateContent(ctx, genai.Text(prompt), pdfBlob)
	if err != nil {
		return nil, fmt.Errorf("failed to generate content: %w", err)
	}

	if len(res.Candidates) == 0 || len(res.Candidates[0].Content.Parts) == 0 {
		return nil, fmt.Errorf("no content returned from gemini")
	}

	part := res.Candidates[0].Content.Parts[0]
	textPart, ok := part.(genai.Text)
	if !ok {
		return nil, fmt.Errorf("unexpected response type from gemini: %T", part)
	}

	var summary Summary
	if err := json.Unmarshal([]byte(textPart), &summary); err != nil {
		return nil, fmt.Errorf("failed to parse json from gemini: %w (raw: %s)", err, textPart)
	}

	return &summary, nil
}
