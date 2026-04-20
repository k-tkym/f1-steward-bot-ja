package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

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
  "category": "ドキュメントの種類（20文字以内）",
  "headline": "主要な内容（40文字以内）",
  "key_points": ["詳細内容の箇条書き（3〜5個程度）"],
  "extra_info": "補足データ。なければ空文字。"
}

※重要: 出力は必ず厳密なJSON形式のみとし、Markdownのコードブロック（` + "```json" + `）で囲まないでください。
※重要: 文字列内に改行を含める場合は、必ずエスケープされた '\n' を使用し、生の改行コード（LF）を含めないでください。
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
	cleanText := string(textPart)
	
	// アプリケーション側での泥臭いサニタイズ
	// 1. Markdownコードブロック（```json, ```）の完全除去
	cleanText = strings.TrimPrefix(cleanText, "```json")
	cleanText = strings.TrimPrefix(cleanText, "```")
	cleanText = strings.TrimSuffix(cleanText, "```")
	cleanText = strings.TrimSpace(cleanText)

	// 2. AIによる誤ったエスケープ（\"）の除去
	//    JSON内でのダブルクォートのエスケープだが、カテゴリ名や見出しに含まれる場合は単なるクォートとして扱う
	cleanText = strings.ReplaceAll(cleanText, "\\\"", "\"")

	// 3. 制御文字や生の改行の除去（JSON構造を破壊するため）
	cleanText = strings.ReplaceAll(cleanText, "\n", " ")
	cleanText = strings.ReplaceAll(cleanText, "\r", " ")
	cleanText = strings.ReplaceAll(cleanText, "\t", " ")

	if err := json.Unmarshal([]byte(cleanText), &summary); err != nil {
		return nil, fmt.Errorf("failed to parse json from gemini: %w (raw: %s)", err, cleanText)
	}

	return &summary, nil
}
