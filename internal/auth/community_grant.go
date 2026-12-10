package auth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/config"
)

// SavedCommunityClient recognizes the fixed first-party registration from the
// local record. The registration ID alone can also be returned by other servers.
func SavedCommunityClient(reg config.ClientReg, clientID string) bool {
	return !reg.Dynamic && IsCommunityClient(reg.ClientID) && IsCommunityClient(clientID)
}

// LegacyCommunityOrigin finds an unambiguous first-party grant to carry over.
func LegacyCommunityOrigin(cfg config.Config, creds map[string]config.Credential) string {
	var origin string
	for base, cred := range creds {
		if base == config.DefaultAPI || cred.AccessToken == "" ||
			!SavedCommunityClient(cfg.Clients[base], cred.ClientID) ||
			(cred.Resource != "" && cred.Resource != Resource(base)) {
			continue
		}
		if origin != "" {
			return ""
		}
		origin = base
	}
	return origin
}

func withoutRedirects(target *api.Client) *api.Client {
	client := *target
	httpClient := *target.HTTP
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.HTTP = &httpClient
	return &client
}

// MoveCommunityGrant exchanges a saved grant with the current first-party API.
// Copying the new grant and recording the previous origin are a single local write.
func MoveCommunityGrant(ctx context.Context, store *config.Store, previous string, target *api.Client) (bool, error) {
	if target.API != config.DefaultAPI || previous == target.API {
		return false, nil
	}
	unlock, err := store.LockCredentials(ctx)
	if err != nil {
		return false, err
	}
	defer unlock()
	creds, err := store.LoadCredentials()
	if err != nil {
		return false, err
	}
	old := creds[previous]
	if creds[target.API].AccessToken != "" {
		return old.MovedTo == target.API, nil
	}
	cfg, err := store.LoadConfig()
	if err != nil {
		return false, err
	}
	if old.AccessToken == "" || old.RefreshToken == "" || old.RefreshUncertain ||
		!SavedCommunityClient(cfg.Clients[previous], old.ClientID) ||
		(old.Resource != "" && old.Resource != Resource(previous)) {
		return false, nil
	}

	// The exchange carries a rotating token. Neither discovery nor the exchange
	// follows redirects, and discovery must identify the expected token endpoint.
	client := withoutRedirects(target)
	discovery, err := Discover(ctx, client)
	if err != nil || discovery.Issuer != target.API || discovery.TokenEndpoint != target.API+"/oauth/token" {
		return false, nil
	}

	// An interrupted exchange may already have consumed the token on the server.
	// Persist this before sending it so another command or restart cannot replay it.
	attempt := old
	attempt.RefreshUncertain = true
	creds[previous] = attempt
	if err := store.SaveCredentials(creds); err != nil {
		return false, err
	}
	var receipt tokenResponse
	if err := client.Form(ctx, "/oauth/token", refreshForm(target.API, old), &receipt); err != nil {
		var rejection *api.Error
		if errors.As(err, &rejection) && rejection.Status == http.StatusBadRequest {
			switch rejection.Code {
			case "invalid_client", "invalid_grant", "invalid_resource", "invalid_scope", "unauthorized_client":
				creds[previous] = old
				return false, store.SaveCredentials(creds)
			}
		}
		return false, nil
	}
	if receipt.Resource != Resource(target.API) || receipt.AccessToken == "" || receipt.RefreshToken == "" ||
		receipt.RefreshToken == old.RefreshToken || !strings.EqualFold(receipt.TokenType, "Bearer") ||
		receipt.ExpiresIn <= 0 || receipt.ExpiresIn > (1<<63-1)/int64(time.Second) {
		return false, nil
	}
	fresh := receipt.credential()
	fresh.ClientID = hearthroomClientID
	creds[previous] = config.Credential{MovedTo: target.API}
	creds[target.API] = fresh
	if err := store.SaveCredentials(creds); err != nil {
		return false, err
	}
	return true, nil
}

func refreshGrant(ctx context.Context, client *api.Client, path string, cred config.Credential) (config.Credential, error) {
	fresh, err := exchange(ctx, client, path, refreshForm(client.API, cred))
	fresh.ClientID = cred.ClientID
	return fresh, err
}

func refreshForm(apiBase string, cred config.Credential) url.Values {
	return url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {cred.RefreshToken},
		"client_id":     {cred.ClientID},
		"resource":      {Resource(apiBase)},
	}
}
