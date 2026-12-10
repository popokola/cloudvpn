package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type tursoClient struct {
	base  string
	token string
	http  *http.Client
}

type sqlValue struct {
	Type  string `json:"type"`
	Value any    `json:"value,omitempty"`
}

type sqlStatement struct {
	SQL  string     `json:"sql"`
	Args []sqlValue `json:"args,omitempty"`
}

type tursoRequest struct {
	Type string        `json:"type"`
	Stmt *sqlStatement `json:"stmt,omitempty"`
}

type sqlResult struct {
	Rows     [][]sqlValue `json:"rows"`
	Affected int          `json:"affected_row_count"`
}

type tursoResponse struct {
	Baton   string `json:"baton"`
	BaseURL string `json:"base_url"`
	Results []struct {
		Type     string `json:"type"`
		Response struct {
			Type   string    `json:"type"`
			Result sqlResult `json:"result"`
		} `json:"response"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	} `json:"results"`
}

type tursoStream struct {
	client *tursoClient
	base   string
	baton  string
}

func parseTursoURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("URL de base Turso invalide")
	}
	if u.Scheme == "libsql" {
		u.Scheme = "https"
	}
	if u.Scheme != "https" {
		return nil, errors.New("Turso requiert une URL libsql:// ou https://")
	}
	u.Path = ""
	return u, nil
}

func newTursoClient(raw, token string) (*tursoClient, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, errors.New("TURSO_DATABASE_URL manquante")
	}
	u, err := parseTursoURL(raw)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("TURSO_AUTH_TOKEN manquant")
	}
	return &tursoClient{
		base: u.String(), token: strings.TrimSpace(token),
		http: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}, nil
}

func (c *tursoClient) stream() *tursoStream {
	return &tursoStream{client: c, base: c.base}
}

func statement(query string, values ...any) tursoRequest {
	stmt := &sqlStatement{SQL: query}
	for _, value := range values {
		var arg sqlValue
		switch v := value.(type) {
		case string:
			arg = sqlValue{Type: "text", Value: v}
		case int:
			arg = sqlValue{Type: "integer", Value: strconv.Itoa(v)}
		case int64:
			arg = sqlValue{Type: "integer", Value: strconv.FormatInt(v, 10)}
		case float64:
			arg = sqlValue{Type: "float", Value: v}
		case bool:
			arg = sqlValue{Type: "integer", Value: "0"}
			if v {
				arg.Value = "1"
			}
		default:
			panic("type de paramètre SQL non géré")
		}
		stmt.Args = append(stmt.Args, arg)
	}
	return tursoRequest{Type: "execute", Stmt: stmt}
}

func (s *tursoStream) call(ctx context.Context, statements ...tursoRequest) ([]sqlResult, error) {
	payload := struct {
		Baton    string         `json:"baton,omitempty"`
		Requests []tursoRequest `json:"requests"`
	}{s.baton, statements}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.base+"/v2/pipeline", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.client.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("connexion Turso : %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Turso HTTP %d", resp.StatusCode)
	}
	var reply tursoResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&reply); err != nil {
		return nil, fmt.Errorf("réponse Turso : %w", err)
	}
	if reply.BaseURL != "" {
		next, err := parseTursoURL(reply.BaseURL)
		origin, _ := url.Parse(s.client.base)
		if err != nil || (next.Host != origin.Host && !(strings.HasSuffix(origin.Hostname(), ".turso.io") &&
			strings.HasSuffix(next.Hostname(), ".turso.io") && next.Port() == "")) {
			return nil, errors.New("Turso a indiqué une adresse de transaction inattendue")
		}
		s.base = next.String()
	}
	s.baton = reply.Baton
	if len(reply.Results) != len(statements) {
		return nil, errors.New("réponse Turso incomplète")
	}
	results := make([]sqlResult, len(statements))
	for i, entry := range reply.Results {
		if entry.Type != "ok" {
			return nil, fmt.Errorf("requête Turso %d refusée (%s)", i+1, entry.Error.Code)
		}
		if entry.Response.Type != statements[i].Type {
			return nil, errors.New("type de réponse Turso inattendu")
		}
		results[i] = entry.Response.Result
	}
	return results, nil
}

func (c *tursoClient) execute(ctx context.Context, commands ...tursoRequest) ([]sqlResult, error) {
	results, err := c.stream().call(ctx, append(commands, tursoRequest{Type: "close"})...)
	if err != nil {
		return nil, err
	}
	return results[:len(commands)], nil
}
