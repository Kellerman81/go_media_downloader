package tmdb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// TMDB's v4 API changes lists in the name of a user: the app (its read
// access token, the configured key) asks for a request token, the user
// approves it on themoviedb.org, and the app trades it for the user's
// access token, which then reads and writes the user's lists.

// V4ListItem is an item of a list: a movie or a series ("tv") by TMDB ID.
type V4ListItem struct {
	MediaType string `json:"media_type"`
	MediaID   int    `json:"media_id"`
}

// V4ApproveURL is where the user approves a request token.
func V4ApproveURL(requestToken string) string {
	return logger.JoinStrings("https://www.themoviedb.org/auth/access?request_token=", requestToken)
}

// v4URL is a v4 endpoint next to the configured v3 base URL.
func (p *Provider) v4URL(path string) string {
	return logger.JoinStrings(
		strings.TrimSuffix(strings.TrimSuffix(p.baseURL, "/"), "/3"),
		"/4",
		path,
	)
}

// v4 sends a v4 request with bearer (the app's or the user's token).
func (p *Provider) v4(ctx context.Context, method, path, bearer string, body, target any) error {
	var payload *bytes.Reader

	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}

		payload = bytes.NewReader(b)
	}

	headers := map[string]string{
		"Authorization": logger.JoinStrings("Bearer ", bearer),
		"Accept":        "application/json",
		"Content-Type":  "application/json;charset=utf-8",
	}

	if payload == nil {
		return p.baseClient.MakeRequestWithHeaders(
			ctx,
			method,
			p.v4URL(path),
			nil,
			target,
			nil,
			headers,
		)
	}

	return p.baseClient.MakeRequestWithHeaders(
		ctx,
		method,
		p.v4URL(path),
		payload,
		target,
		nil,
		headers,
	)
}

// V4RequestToken asks for a request token the user approves; redirect is
// where TMDB sends the browser afterwards ("" none).
func (p *Provider) V4RequestToken(ctx context.Context, redirect string) (string, error) {
	var out struct {
		Success      bool   `json:"success"`
		RequestToken string `json:"request_token"`
	}

	body := make(map[string]string)
	if redirect != "" {
		body["redirect_to"] = redirect
	}

	if err := p.v4(ctx, "POST", "/auth/request_token", p.apiKey, body, &out); err != nil {
		return "", err
	}

	if out.RequestToken == "" {
		return "", errors.New("tmdb: no request token")
	}

	return out.RequestToken, nil
}

// V4AccessToken trades an approved request token for the user's access
// token and account ID.
func (p *Provider) V4AccessToken(ctx context.Context, requestToken string) (string, string, error) {
	var out struct {
		Success     bool   `json:"success"`
		AccessToken string `json:"access_token"`
		AccountID   string `json:"account_id"`
	}

	if err := p.v4(
		ctx,
		"POST",
		"/auth/access_token",
		p.apiKey,
		map[string]string{"request_token": requestToken},
		&out,
	); err != nil {
		return "", "", err
	}

	if out.AccessToken == "" {
		return "", "", errors.New("tmdb: the request token wasn't approved")
	}

	return out.AccessToken, out.AccountID, nil
}

type v4ListItemsOutResults struct {
	ID        int    `json:"id"`
	MediaType string `json:"media_type"`
}

// V4ListItems are all items of a list, read with the user's token (also
// private lists).
func (p *Provider) V4ListItems(
	ctx context.Context,
	listID int,
	userToken string,
) ([]V4ListItem, error) {
	var items []V4ListItem

	for page := 1; page <= 500; page++ {
		var out struct {
			TotalPages int                     `json:"total_pages"`
			Results    []v4ListItemsOutResults `json:"results"`
		}

		if err := p.v4(
			ctx,
			"GET",
			fmt.Sprintf("/list/%d?page=%d", listID, page),
			userToken,
			nil,
			&out,
		); err != nil {
			return items, err
		}

		values := out.Results
		for valueIndex := range values {
			r := values[valueIndex]

			items = append(items, V4ListItem{MediaType: r.MediaType, MediaID: r.ID})
		}

		if page >= out.TotalPages {
			break
		}
	}

	return items, nil
}

// V4RemoveListItems removes items from a list of the user.
func (p *Provider) V4RemoveListItems(
	ctx context.Context,
	listID int,
	userToken string,
	items []V4ListItem,
) error {
	for len(items) > 0 {
		n := min(len(items), 100)

		if err := p.v4(
			ctx,
			"DELETE",
			fmt.Sprintf("/list/%d/items", listID),
			userToken,
			map[string]any{"items": items[:n]},
			nil,
		); err != nil {
			return err
		}

		items = items[n:]
	}

	return nil
}

// V4AddListItems adds items to a list of the user (TMDB skips ones it has).
func (p *Provider) V4AddListItems(
	ctx context.Context,
	listID int,
	userToken string,
	items []V4ListItem,
) error {
	for len(items) > 0 {
		n := min(len(items), 100)

		if err := p.v4(
			ctx,
			"POST",
			fmt.Sprintf("/list/%d/items", listID),
			userToken,
			map[string]any{"items": items[:n]},
			nil,
		); err != nil {
			return err
		}

		items = items[n:]
	}

	return nil
}
