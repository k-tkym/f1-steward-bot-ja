package twitter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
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

func (c *Client) PostTweet(text string, replyToID string) (string, error) {
	reqBody := TweetRequest{
		Text: text,
	}
	if replyToID != "" {
		reqBody.Reply = &Reply{InReplyToTweetID: replyToID}
	}

	b, _ := json.Marshal(reqBody)
	resp, err := c.httpClient.Post("https://api.twitter.com/2/tweets", "application/json", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("failed to post tweet: HTTP %d, body: %s", resp.StatusCode, string(bodyBytes))
	}

	var tr TweetResponse
	if err := json.Unmarshal(bodyBytes, &tr); err != nil {
		return "", err
	}
	return tr.Data.ID, nil
}

func (c *Client) PostThread(tweets []string) error {
	var lastID string
	for i, t := range tweets {
		if i > 0 {
			// スレッドの連続投稿時、Xサーバー側のスパム判定や同期遅延を回避するため少し待つ
			time.Sleep(3 * time.Second)
		}
		id, err := c.PostTweet(t, lastID)
		if err != nil {
			return err
		}
		lastID = id
	}
	return nil
}
