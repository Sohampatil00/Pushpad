package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/github"
	"github.com/Sohampatil00/Pushpad/internal/store"
)

const SessionCookie = "pushpad_session"

type Service struct {
	Provider    github.OAuthClient
	mu          sync.Mutex
	states      map[string]time.Time
	users       store.Repository
	key         []byte
	previousKey []byte
}

type Session struct {
	UserID      string
	GitHubToken string
	ExpiresAt   time.Time
}

func New(provider github.OAuthClient, users store.Repository) *Service {
	return NewWithEncryptionKeys(provider, users, "", "")
}

func NewWithEncryptionKey(provider github.OAuthClient, users store.Repository, secret string) *Service {
	return NewWithEncryptionKeys(provider, users, secret, "")
}

func NewWithEncryptionKeys(provider github.OAuthClient, users store.Repository, current, previous string) *Service {
	var key []byte
	var previousKey []byte
	if current != "" {
		sum := sha256.Sum256([]byte(current))
		key = sum[:]
	}
	if previous != "" {
		sum := sha256.Sum256([]byte(previous))
		previousKey = sum[:]
	}
	return &Service{Provider: provider, states: make(map[string]time.Time), users: users, key: key, previousKey: previousKey}
}

func (s *Service) Begin() (string, string, error) {
	state, err := randomToken(32)
	if err != nil {
		return "", "", err
	}
	s.mu.Lock()
	for key, expires := range s.states {
		if time.Now().After(expires) {
			delete(s.states, key)
		}
	}
	s.states[state] = time.Now().Add(10 * time.Minute)
	s.mu.Unlock()
	return state, s.Provider.AuthorizationURL(state), nil
}

func (s *Service) Complete(ctx context.Context, state, code string) (string, github.User, error) {
	s.mu.Lock()
	expires, ok := s.states[state]
	delete(s.states, state)
	s.mu.Unlock()
	if !ok || time.Now().After(expires) {
		return "", github.User{}, errors.New("invalid or expired OAuth state")
	}
	token, err := s.Provider.ExchangeCode(ctx, code)
	if err != nil {
		return "", github.User{}, err
	}
	user, err := s.Provider.GetUser(ctx, token)
	if err != nil {
		return "", github.User{}, err
	}
	if user.ID <= 0 || user.Login == "" {
		return "", github.User{}, errors.New("invalid GitHub identity")
	}
	storedUser, err := s.users.UpsertGitHubUser(ctx, user.ID, user.Login, user.AvatarURL)
	if err != nil {
		return "", github.User{}, err
	}
	sessionToken, err := randomToken(32)
	if err != nil {
		return "", github.User{}, err
	}
	ciphertext, err := s.encrypt(token)
	if err != nil {
		return "", github.User{}, err
	}
	if err := s.users.UpsertOAuthToken(ctx, storedUser.ID, ciphertext); err != nil {
		return "", github.User{}, err
	}
	expiresAt := time.Now().Add(24 * time.Hour)
	if err := s.users.CreateSession(ctx, storedUser.ID, hashToken(sessionToken), expiresAt); err != nil {
		return "", github.User{}, err
	}
	return sessionToken, user, nil
}

func (s *Service) SessionFromRequest(r *http.Request) (Session, bool) {
	cookie, err := r.Cookie(SessionCookie)
	if err != nil {
		return Session{}, false
	}
	record, err := s.users.GetSession(r.Context(), hashToken(cookie.Value))
	if err != nil {
		return Session{}, false
	}
	token, err := s.TokenForUser(r.Context(), record.UserID)
	if err != nil {
		return Session{}, false
	}
	return Session{UserID: record.UserID, GitHubToken: token, ExpiresAt: record.ExpiresAt}, true
}

func (s *Service) TokenForUser(ctx context.Context, userID string) (string, error) {
	ciphertext, err := s.users.GetOAuthToken(ctx, userID)
	if err != nil {
		return "", err
	}
	return s.decrypt(ciphertext)
}

func (s *Service) HasSession(r *http.Request) bool { _, ok := s.SessionFromRequest(r); return ok }

func (s *Service) Logout(r *http.Request) {
	if cookie, err := r.Cookie(SessionCookie); err == nil {
		_ = s.users.DeleteSession(context.Background(), hashToken(cookie.Value))
	}
}

func (s *Service) Repositories(ctx context.Context, r *http.Request) ([]github.Repository, bool, error) {
	session, ok := s.SessionFromRequest(r)
	if !ok {
		return nil, false, nil
	}
	repositories, err := s.Provider.ListRepositories(ctx, session.GitHubToken)
	return repositories, true, err
}

func (s *Service) RegisterWebhook(ctx context.Context, r *http.Request, repositoryFullName, callbackURL, secret string) error {
	session, ok := s.SessionFromRequest(r)
	if !ok {
		return errors.New("authentication required")
	}
	return s.Provider.CreateWebhook(ctx, session.GitHubToken, repositoryFullName, callbackURL, secret)
}

func randomToken(size int) (string, error) {
	data := make([]byte, size)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return hex.EncodeToString(data), nil
}

func RandomToken(size int) (string, error) { return randomToken(size) }

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *Service) encrypt(value string) ([]byte, error) {
	if len(s.key) == 0 {
		return []byte(value), nil
	}
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, []byte(value), nil), nil
}

func (s *Service) decrypt(value []byte) (string, error) {
	if len(s.key) == 0 && len(s.previousKey) == 0 {
		return string(value), nil
	}
	for _, key := range [][]byte{s.key, s.previousKey} {
		if len(key) == 0 {
			continue
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			continue
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil || len(value) < gcm.NonceSize() {
			continue
		}
		nonce, ciphertext := value[:gcm.NonceSize()], value[gcm.NonceSize():]
		plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
		if err == nil {
			return string(plaintext), nil
		}
	}
	return "", fmt.Errorf("decrypt OAuth token: no configured key could decrypt value")
}
