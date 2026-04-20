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
あなたはF1の高度な専門知識を持つシニア・アナリストです。提供されたFIA公式ドキュメント（PDF）を精査し、その内容を詳細かつ専門的に【日本語】で要約してJSON形式で出力してください。
単なる概要だけでなく、以下の要素を含めるようにしてください：
- 事案の発生理由と背景（該当する場合）
- 関連する規定（FIA規則の条項など）
- 具体的なペナルティの内容、またはセッション結果の重要な変化
- 技術的な詳細（パーツ、テレメトリ、タイムなど）があれば必ず含める

出力JSONフォーマット（すべて日本語で記述すること）：
{
  "category": "ドキュメントの種類（20文字以内）",
  "headline": "主要な内容の要約（40文字以内）",
  "key_points": [
    "詳細な分析（5〜10個程度）。テレメトリの解釈、規定の適用理由などを日本語で専門的に詳しく解説。"
  ],
  "extra_info": "補足、主要な数値データ、他チームへの影響など。"
}

※重要: 出力は必ず日本語で行い、厳密なJSON形式のみとしてください。Markdownのコードブロックで囲まないでください。
※重要: 文字列内改行は '\n' でエスケープしてください。
※重要: 簡潔にまとめる必要はありません。F1ファンが満足するような、深みのある濃い情報を【日本語】で出力してください。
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
