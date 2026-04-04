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
	Decision      string          `json:"decision"`       // 結論（判決）
	Facts         string          `json:"facts"`          // 実情（何が起きたか）
	ReasoningRaw  json.RawMessage `json:"reasoning"`      // 判決の理由（JSONそのまま）
	Regulation    string          `json:"regulation"`     // 該当する規則
	PenaltyPoints string          `json:"penalty_points"` // ペナルティポイント（あれば）
}

// GetReasoning は、Reasoning を []string に正規化して返します。
func (s *Summary) GetReasoning() []string {
	var arr []string
	if err := json.Unmarshal(s.ReasoningRaw, &arr); err == nil {
		return arr
	}
	var str string
	if err := json.Unmarshal(s.ReasoningRaw, &str); err == nil {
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

	model := client.GenerativeModel("gemini-2.0-flash")
	model.ResponseMIMEType = "application/json"
	
	prompt := `
あなたはF1の専門的なアシスタントです。提供されたFIAスチュワードの公式判決ドキュメント（PDF）を読み取り、以下のJSONフォーマットに従って日本語で要約を出力してください。
X（Twitter）にスレッド形式で投稿するためのデータとして使われます。

{
  "decision": "判決の要約（例：5秒タイムペナルティ、追加措置なし、等）。40文字以内。",
  "facts": "何が起きたのかの簡潔な説明（例：1コーナーで車1と車2が接触）。60文字以内。",
  "reasoning": ["スチュワードがそう判断した理由を、箇条書きの配列で出力してください。有力な証拠（映像、テレメトリ等）への言及を含めてください"],
  "regulation": "違反したとされる規則（例：競技規約 第33.3条）。不明な場合は空文字。",
  "penalty_points": "付与されたペナルティポイント（例：2ポイント）。なしの場合は空文字。"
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
