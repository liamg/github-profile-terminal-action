package profile

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// graphql runs a GitHub GraphQL query. The default Actions token can read public data through GraphQL,
// whereas some REST endpoints (e.g. stargazers of other repos) refuse it.
func (p *Profile) graphql(ctx context.Context, query string, vars map[string]interface{}, out interface{}) error {
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 2 * time.Second)
		}
		var retry bool
		if retry, err = p.graphqlOnce(ctx, query, vars, out); !retry {
			return err
		}
	}
	return err
}

func (p *Profile) graphqlOnce(ctx context.Context, query string, vars map[string]interface{}, out interface{}) (bool, error) {
	body, err := json.Marshal(map[string]interface{}{"query": query, "variables": vars})
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.github.com/graphql", bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.token != "" {
		req.Header.Set("Authorization", "bearer "+p.token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return true, fmt.Errorf("graphql request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 500 {
		return true, fmt.Errorf("graphql request failed with status %d", resp.StatusCode)
	}

	var envelope struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return false, fmt.Errorf("failed to decode graphql response (status %d): %w", resp.StatusCode, err)
	}
	if len(envelope.Errors) > 0 {
		msg := envelope.Errors[0].Message
		if strings.Contains(msg, "Resource not accessible by integration") {
			return false, fmt.Errorf("graphql error: %s: the default GITHUB_TOKEN can't read your other repositories, "+
				"so pass a fine-grained personal access token with read-only access to public repositories as the token input", msg)
		}
		return false, fmt.Errorf("graphql error: %s", msg)
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("graphql request failed with status %d", resp.StatusCode)
	}
	return false, json.Unmarshal(envelope.Data, out)
}
