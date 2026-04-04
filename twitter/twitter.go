package twitter

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"time"

	"github.com/dghubble/oauth1"
)

type Config struct {
	ConsumerKey       string
	ConsumerSecret    string
	AccessToken       string
	AccessTokenSecret string
}

type Client struct {
	httpClient *http.Client
}

func NewClient(cfg Config) *Client {
	config := oauth1.NewConfig(cfg.ConsumerKey, cfg.ConsumerSecret)
	token := oauth1.NewToken(cfg.AccessToken, cfg.AccessTokenSecret)
	httpClient := config.Client(oauth1.NoContext, token)
	return &Client{httpClient: httpClient}
}

type TweetRequest struct {
	Text  string `json:"text"`
	Reply *Reply `json:"reply,omitempty"`
}

type Reply struct {
	InReplyToTweetID string `json:"in_reply_to_tweet_id"`
}

type TweetResponse struct {
	Data struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	} `json:"data"`
}

type APIError struct {
	StatusCode int
	Body       string
	RequestID  string
	ReplyToID  string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Twitter API error: status=%d, request_id=%s, reply_to=%s, body=%s", e.StatusCode, e.RequestID, e.ReplyToID, e.Body)
}

func (c *Client) PostTweet(text string, replyToID string) (string, error) {
	reqBody := TweetRequest{
		Text: text,
	}
	if replyToID != "" {
		reqBody.Reply = &Reply{InReplyToTweetID: replyToID}
	}

	b, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("failed to marshal tweet request: %w", err)
	}

	resp, err := c.httpClient.Post("https://api.twitter.com/2/tweets", "application/json", bytes.NewReader(b))
	if err != nil {
		return "", fmt.Errorf("failed to send post request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		reqID := resp.Header.Get("x-request-id")
		return "", &APIError{
			StatusCode: resp.StatusCode,
			Body:       string(bodyBytes),
			RequestID:  reqID,
			ReplyToID:  replyToID,
		}
	}

	var tr TweetResponse
	if err := json.Unmarshal(bodyBytes, &tr); err != nil {
		return "", fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return tr.Data.ID, nil
}

func (c *Client) PostThread(tweets []string) ([]string, error) {
	var postedIDs []string
	var lastID string

	for i, t := range tweets {
		if i > 0 {
			// 成功したツイートの間にも3秒程度のベースディレイを設ける（スパム判定回避）
			time.Sleep(3 * time.Second)
		}

		var id string
		var err error

		maxRetries := 3
		backoff := 1500 * time.Millisecond

		for attempt := 0; attempt <= maxRetries; attempt++ {
			if attempt > 0 {
				// 指数バックオフ + ジッター
				jitter := time.Duration(rand.Intn(500)) * time.Millisecond
				time.Sleep(backoff + jitter)
				backoff *= 2
				log.Printf("Retrying post (thread index %d), attempt %d", i, attempt)
			}

			id, err = c.PostTweet(t, lastID)
			if err == nil {
				break
			}

			// リトライ可否の判定
			shouldRetry := false
			var apiErr *APIError
			if errors.As(err, &apiErr) {
				// 429 (Too Many Requests), 500番台, 403 (一時的制限の可能性) はリトライ
				if apiErr.StatusCode == 429 || apiErr.StatusCode >= 500 || apiErr.StatusCode == 403 {
					shouldRetry = true
					log.Printf("API error %d on thread index %d: %s. Retrying...", apiErr.StatusCode, i, apiErr.Body)
				}
			} else {
				// ネットワークエラー等の一時的エラー（タイムアウト等）をリトライ対象にする
				var netErr net.Error
				if errors.As(err, &netErr) && (netErr.Timeout() || netErr.Temporary()) {
					shouldRetry = true
					log.Printf("Temporary network error on thread index %d: %v. Retrying...", i, err)
				}
			}

			if !shouldRetry {
				log.Printf("Non-retryable error on thread index %d: %v", i, err)
				break
			}
		}

		if err != nil {
			return postedIDs, fmt.Errorf("failed at thread index %d (reply_to=%s): %w", i, lastID, err)
		}
		lastID = id
		postedIDs = append(postedIDs, id)
	}
	return postedIDs, nil
}

		if err != nil {
			return postedIDs, fmt.Errorf("failed at thread index %d (reply_to=%s): %w", i, lastID, err)
		}
		lastID = id
		postedIDs = append(postedIDs, id)
	}
	return postedIDs, nil
}
