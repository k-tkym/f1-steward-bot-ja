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
	Conclusion string          `json:"conclusion"`
	Details    json.RawMessage `json:"details"`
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

	model := client.GenerativeModel("gemini-1.5-flash-latest")
	model.ResponseMIMEType = "application/json"
	
	prompt := `
あなたはF1の専門的なアシスタントです。提供されたFIAスチュワードの公式判決ドキュメント（PDF）を読み取り、以下のJSONフォーマットに従って日本語で要約を出力してください。
X（Twitter）にスレッド形式で投稿するためのデータとして使われます。

{
  "conclusion": "60文字以内の結論。ペナルティなどが誰に科されたのか端的に。",
  "details": "追加のスレッドにぶら下げるための詳細な理由や背景の要約（箇条書きなどを使い分かりやすく。必ず配列ではなく1つの文字列として出力してください）。"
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
