# F1 Steward Bot 🏎️⚖️

FIA公式の[Decision Documents（スチュワード判定などの公式文書）](https://www.fia.com/documents/championships/fia-formula-one-world-championship-14) を自動で監視し、最新のPDFドキュメントをAI(Gemini)で要約してX(Twitter)にスレッド形式で自動投稿するボットです。

## 構成・技術スタック
- **言語**: Go 1.22+
- **スクレイピング**: `github.com/PuerkitoBio/goquery`
- **AI要約**: `github.com/google/generative-ai-go` (Model: Gemini 1.5 Flash)
- **X投稿**: `github.com/dghubble/oauth1` (API v2)
- **インフラ/自動化**: GitHub Actions (Cronによる定期実行)

## 特徴
1. **サーバーレス＆完全無料運用**:
   GitHub Actionsと各APIの無料枠内で動作するように設計しています。
   公開（Public）リポジトリに設定すれば、GitHub Actionsが無料で無制限にお使いいただけます。
2. **AIによる要約**:
   長くて英語で分かりづらいPDF文書から、端的な「結論（誰にどんなペナルティが科されたか等）」と「理由の詳細」をAIが日本語で抽出・翻訳し、Xの文字数制限に合わせてリプライツリー形式でポストします。
3. **自動状態管理 (`state.json`)**:
   解析済みのPDFのURLは `state.json` に記録され、リポジトリに自動コミットされます。これにより、同一ドキュメントが重複して投稿されることはありません。

## セットアップ手順 (自動投稿を動かす場合)

1. **リポジトリの準備**  
   このリポジトリをご自身のアカウントにForkするか、クローンして個人のリポジトリを作成してください。Publicリポジトリにすることを推奨します。

2. **APIキーの取得**
   - **X (Twitter) API**: [Developer Portal](https://developer.twitter.com/) にてProjectとAppを作成し、User Authentication設定を有効化した上で、**Consumer Keys** と **Authentication Tokens** (Read and Write 権限) を取得します。
   - **Gemini API**: [Google AI Studio](https://aistudio.google.com/) から無料のAPIキーを取得します。

3. **GitHub Secretsの設定**  
   リポジトリの **Settings > Secrets and variables > Actions** に以下の変数を追加（New repository secret）してください。
   - `GEMINI_API_KEY`: 取得したGeminiのAPIキー
   - `X_CONSUMER_KEY`: XのAPI Key (Consumer Key)
   - `X_CONSUMER_SECRET`: XのAPI Key Secret (Consumer Secret)
   - `X_ACCESS_TOKEN`: XのAccess Token
   - `X_ACCESS_TOKEN_SECRET`: XのAccess Token Secret

4. **GitHub Actionsの有効化**  
   **Actions** タブを開き、「I understand my workflows, go ahead and enable them」からワークフローを有効化してください。
   初回は左メニューの `Check and Post F1 Documents` を選択し、`Run workflow` ボタンから手動で実行（workflow_dispatch）してみてください。
   ※ 初回実行時には「まだ投稿されていない過去の判定」が大量に見つかりますが、APIキーが設定されている場合は1件ずつ処理され順次記録されていきます。

## ローカルでの実行・テスト

手元の環境で開発やテストを行いたい場合は、Go環境を用意した上で、直に環境変数を設定して実行できます。

```bash
# 環境変数をセットする (.env ファイルを定義して読み込むなどを推奨します)
export GEMINI_API_KEY="your-api-key"
export X_CONSUMER_KEY="your-consumer-key"
...

# スクリプトを実行
go run main.go
```
