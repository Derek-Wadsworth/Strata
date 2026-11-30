package host

import (
	"context"
	"fmt"

	"github.com/Derek-Wadsworth/Strata/internal/credstore"
)

// ProviderFactory builds a Provider for a kind + base URL.
type ProviderFactory func(kind ProviderKind, baseURL string) (Provider, error)

// Account manages the active host session for the desktop/CLI.
type Account struct {
	Store credstore.Store
	New   ProviderFactory
}

// NewAccount uses the given credential store and provider factory.
func NewAccount(store credstore.Store, factory ProviderFactory) *Account {
	if store == nil {
		store = credstore.NewKeyring()
	}
	return &Account{Store: store, New: factory}
}

// SignIn authenticates, stores the token in the keychain, and returns the session.
func (a *Account) SignIn(ctx context.Context, kind ProviderKind, baseURL string, creds Credentials) (Session, error) {
	if a.New == nil {
		return Session{}, fmt.Errorf("host provider factory not configured")
	}
	p, err := a.New(kind, baseURL)
	if err != nil {
		return Session{}, err
	}
	token, user, err := p.SignIn(ctx, creds)
	if err != nil {
		return Session{}, err
	}
	if err := a.save(p.Kind(), p.BaseURL(), token); err != nil {
		return Session{}, err
	}
	return Session{Kind: p.Kind(), BaseURL: p.BaseURL(), Token: token, User: user}, nil
}

// SignOut clears stored credentials.
func (a *Account) SignOut() error {
	_ = a.Store.Delete(credstore.KeyToken)
	_ = a.Store.Delete(credstore.KeyBaseURL)
	_ = a.Store.Delete(credstore.KeyKind)
	return nil
}

// Current returns the saved session and validates the token when online.
func (a *Account) Current(ctx context.Context) (Session, error) {
	p, token, err := a.Provider()
	if err != nil {
		return Session{}, err
	}
	user, err := p.WhoAmI(ctx, token)
	if err != nil {
		return Session{}, err
	}
	return Session{Kind: p.Kind(), BaseURL: p.BaseURL(), Token: token, User: user}, nil
}

// Provider returns the active provider and token without calling the network.
func (a *Account) Provider() (Provider, string, error) {
	token, err := a.Store.Get(credstore.KeyToken)
	if err != nil {
		return nil, "", ErrNotSignedIn
	}
	baseURL, err := a.Store.Get(credstore.KeyBaseURL)
	if err != nil || baseURL == "" {
		return nil, "", ErrNotSignedIn
	}
	kindStr, _ := a.Store.Get(credstore.KeyKind)
	kind := ProviderKind(kindStr)
	if kind == "" {
		kind = KindStrata
	}
	if a.New == nil {
		return nil, "", fmt.Errorf("host provider factory not configured")
	}
	p, err := a.New(kind, baseURL)
	if err != nil {
		return nil, "", err
	}
	return p, token, nil
}

func (a *Account) save(kind ProviderKind, baseURL, token string) error {
	if kind == "" {
		kind = KindStrata
	}
	if err := a.Store.Set(credstore.KeyKind, string(kind)); err != nil {
		return err
	}
	if err := a.Store.Set(credstore.KeyBaseURL, baseURL); err != nil {
		return err
	}
	return a.Store.Set(credstore.KeyToken, token)
}
