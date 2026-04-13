package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"time"

	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jwt"
	"golang.org/x/oauth2"
)

var (
	oauth2Config *oauth2.Config
	jwksCache    *jwk.Cache
)

func initAuth() error {
	clientID := os.Getenv("CLIENT_ID")
	clientSecret := os.Getenv("CLIENT_SECRET")
	cognitoDomain := os.Getenv("COGNITO_DOMAIN")
	callbackURL := os.Getenv("CALLBACK_URL")
	jwksURL := os.Getenv("COGNITO_JWKS_URL")

	if clientID == "" || cognitoDomain == "" || callbackURL == "" || jwksURL == "" {
		return fmt.Errorf("missing required Cognito environment variables")
	}

	oauth2Config = &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  callbackURL,
		Endpoint: oauth2.Endpoint{
			AuthURL:  cognitoDomain + "/oauth2/authorize",
			TokenURL: cognitoDomain + "/oauth2/token",
		},
		Scopes: []string{"openid", "email", "profile"},
	}

	// Setup JWKS caching
	jwksCache = jwk.NewCache(context.Background())
	err := jwksCache.Register(jwksURL, jwk.WithMinRefreshInterval(15*time.Minute))
	if err != nil {
		return fmt.Errorf("failed to register JWKS URL: %v", err)
	}

	// Prefetch JWKS (ignore error if it fails on cold start, it will retry on demand)
	_, _ = jwksCache.Refresh(context.Background(), jwksURL)

	return nil
}

func generateState() string {
	b := make([]byte, 16)
	rand.Read(b)
	return base64.URLEncoding.EncodeToString(b)
}

func validateToken(ctx context.Context, tokenString string) (jwt.Token, error) {
	jwksURL := os.Getenv("COGNITO_JWKS_URL")
	
	// Get keyset from cache
	keyset, err := jwksCache.Get(ctx, jwksURL)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch JWKS: %w", err)
	}

	// Parse and validate the JWT token
	parsedToken, err := jwt.Parse(
		[]byte(tokenString),
		jwt.WithKeySet(keyset),
		jwt.WithValidate(true),
	)
	if err != nil {
		return nil, fmt.Errorf("invalid token: %w", err)
	}

	// Optionally check client ID claim here
	// clientID := os.Getenv("CLIENT_ID")
	// if aud, ok := parsedToken.Audience(); ok && len(aud) > 0 && aud[0] != clientID { ... }

	return parsedToken, nil
}
