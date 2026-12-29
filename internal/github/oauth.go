package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type User struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	AvatarURL string `json:"avatar_url"`
}

type Repository struct {
	ID            int64  `json:"id"`
	FullName      string `json:"full_name"`
	Private       bool   `json:"private"`
	DefaultBranch string `json:"default_branch"`
}

type OAuthClient interface {
	AuthorizationURL(state string) string
	ExchangeCode(context.Context, string) (string, error)
	GetUser(context.Context, string) (User, error)
	ListRepositories(context.Context, string) ([]Repository, error)
	CreateWebhook(context.Context, string, string, string, string) error
}

type HTTPClient struct {
	PreviewEvents bool
	Client        *http.Client
	ClientID      string
	ClientSecret  string
	CallbackURL   string
	APIBaseURL    string
}

func NewHTTPClient(clientID, clientSecret, callbackURL string) *HTTPClient {
	return &HTTPClient{Client: &http.Client{Timeout: 20 * time.Second}, ClientID: clientID, ClientSecret: clientSecret, CallbackURL: callbackURL, APIBaseURL: "https://api.github.com"}
}

func (c *HTTPClient) AuthorizationURL(state string) string {
	values := url.Values{"client_id": {c.ClientID}, "redirect_uri": {c.CallbackURL}, "scope": {"repo"}, "state": {state}}
	return "https://github.com/login/oauth/authorize?" + values.Encode()
}

func (c *HTTPClient) ExchangeCode(ctx context.Context, code string) (string, error) {
	body := strings.NewReader(url.Values{"client_id": {c.ClientID}, "client_secret": {c.ClientSecret}, "code": {code}, "redirect_uri": {c.CallbackURL}}.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://github.com/login/oauth/access_token", body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := c.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode/100 != 2 {
		return "", fmt.Errorf("GitHub token exchange returned HTTP %d", response.StatusCode)
	}
	var payload struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return "", err
	}
	if payload.AccessToken == "" {
		return "", fmt.Errorf("GitHub token exchange failed: %s", payload.Error)
	}
	return payload.AccessToken, nil
}

func (c *HTTPClient) GetUser(ctx context.Context, token string) (User, error) {
	var user User
	if err := c.getJSON(ctx, "/user", token, &user); err != nil {
		return User{}, err
	}
	return user, nil
}

func (c *HTTPClient) ListRepositories(ctx context.Context, token string) ([]Repository, error) {
	repositories := make([]Repository, 0)
	for page := 1; page <= 100; page++ {
		var batch []Repository
		if err := c.getJSON(ctx, fmt.Sprintf("/user/repos?sort=updated&per_page=100&page=%d", page), token, &batch); err != nil {
			return nil, err
		}
		repositories = append(repositories, batch...)
		if len(batch) < 100 {
			return repositories, nil
		}
	}
	return repositories, nil
}

func (c *HTTPClient) CreateWebhook(ctx context.Context, token, repositoryFullName, callbackURL, secret string) error {
	events := []string{"push"}
	if c.PreviewEvents {
		events = append(events, "pull_request")
	}
	body, err := json.Marshal(map[string]any{"name": "web", "active": true, "events": events, "config": map[string]string{"url": callbackURL, "content_type": "json", "secret": secret, "insecure_ssl": "0"}})
	if err != nil {
		return err
	}
	parts := strings.Split(repositoryFullName, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return fmt.Errorf("invalid GitHub repository")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.APIBaseURL+"/repos/"+url.PathEscape(parts[0])+"/"+url.PathEscape(parts[1])+"/hooks", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	setGitHubHeaders(req, token)
	req.Header.Set("Content-Type", "application/json")
	response, err := c.Client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		return fmt.Errorf("GitHub webhook registration returned HTTP %d", response.StatusCode)
	}
	return nil
}

func (c *HTTPClient) getJSON(ctx context.Context, path, token string, target any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.APIBaseURL+path, nil)
	if err != nil {
		return err
	}
	setGitHubHeaders(req, token)
	response, err := c.Client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode/100 != 2 {
		return fmt.Errorf("GitHub API returned HTTP %d", response.StatusCode)
	}
	return json.NewDecoder(response.Body).Decode(target)
}

func setGitHubHeaders(req *http.Request, token string) {
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "Bearer "+token)
}
