package config

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"
)

type Credential struct {
	SessionID    string  `json:"session_id,omitempty"`
	ClientID     string  `json:"client_id"`
	AccessToken  string  `json:"access_token"`
	RefreshToken string  `json:"refresh_token,omitempty"`
	TokenType    string  `json:"token_type"`
	ExpiresAt    float64 `json:"expires_at"`
	Scope        string  `json:"scope,omitempty"`
	Resource     string  `json:"resource,omitempty"`
}

func credsPath() string {
	return filepath.Join(configPath(), "credentials.json")
}

func loadAllCreds(path string) (map[string]*Credential, error) {
	data, err := readCredentialFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return make(map[string]*Credential), nil
	}
	if err != nil {
		return nil, err
	}
	var creds map[string]*Credential
	if err := json.Unmarshal(data, &creds); err != nil {
		return nil, err
	}
	if creds == nil {
		creds = make(map[string]*Credential)
	}
	return creds, nil
}

func LoadCredentials(server string) (*Credential, error) {
	key, err := serverKey(server)
	if err != nil {
		return nil, err
	}
	all, err := loadAllCreds(credsPath())
	if err != nil {
		return nil, err
	}
	return all[key], nil
}

func SaveCredentials(server string, cred *Credential) error {
	return saveCredentials(context.Background(), server, cred)
}

// SaveSignIn gives each completed sign-in its own local identity. Some OAuth
// issuers can reuse a client registration across separate authorizations.
func SaveSignIn(ctx context.Context, server string, cred *Credential) error {
	login := *cred
	login.SessionID = rand.Text()
	return saveCredentials(ctx, server, &login)
}

func saveCredentials(ctx context.Context, server string, cred *Credential) error {
	_, err := editCredentials(ctx, server, true, func(creds map[string]*Credential, key string) bool {
		creds[key] = cred
		return true
	})
	return err
}

func RemoveCredentials(server string) (bool, error) {
	return RemoveCredentialsContext(context.Background(), server)
}

func RemoveCredentialsContext(ctx context.Context, server string) (bool, error) {
	return editCredentials(ctx, server, false, func(creds map[string]*Credential, key string) bool {
		if _, ok := creds[key]; !ok {
			return false
		}
		delete(creds, key)
		return true
	})
}

// ReplaceCredentials stores a refresh result only while the login it refreshed
// is still present. A logout or a sign-in that raced the exchange wins.
func ReplaceCredentials(ctx context.Context, server string, current Credential, next *Credential) (bool, error) {
	return editCredentials(ctx, server, false, func(creds map[string]*Credential, key string) bool {
		if saved := creds[key]; saved == nil || *saved != current {
			return false
		}
		creds[key] = next
		return true
	})
}

// editCredentials serializes read-modify-write across all server entries.
// The lock covers local I/O only, so a remote refresh cannot block logout or
// a different server's session while it waits for the provider.
func editCredentials(ctx context.Context, server string, create bool, edit func(map[string]*Credential, string) bool) (bool, error) {
	key, err := serverKey(server)
	if err != nil {
		return false, err
	}
	path := credsPath()
	release, err := lockConfigFile(ctx, path+".lock", create)
	if !create && errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer release()
	creds, err := loadAllCreds(path)
	if err != nil || !edit(creds, key) {
		return false, err
	}
	if err := atomicWriteJSON(path, creds, 0o600); err != nil {
		return false, err
	}
	return true, nil
}

// LockCredentialRefresh coordinates OAuth exchanges for one server across CLI
// processes. Callers reload the credential after acquiring it.
func LockCredentialRefresh(ctx context.Context, server string) (release func(), err error) {
	key, err := serverKey(server)
	if err != nil {
		return nil, err
	}
	name := fmt.Sprintf("refresh-%x.lock", sha256.Sum256([]byte(key)))
	return lockConfigFile(ctx, filepath.Join(configPath(), name), false)
}

func IsTokenExpired(cred *Credential) bool {
	return float64(time.Now().Unix()) >= cred.ExpiresAt
}

// TokenRefreshDue allows a minute for clients to renew before expiry.
func TokenRefreshDue(cred *Credential) bool {
	return float64(time.Now().Unix()) >= (cred.ExpiresAt - 60)
}
