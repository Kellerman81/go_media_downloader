package apprise

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/goccy/go-json"
)

//
// Apprise Provider - Universal notification gateway
// Fully typed implementation with BaseClient infrastructure
//

// Provider implements the NotificationProvider interface for Apprise.
type Provider struct {
	*base.BaseClient
	host    string
	port    int
	token   string
	baseURL string
	urls    []string // Notification service URLs
	useSSL  bool
}

// NewProvider creates a new Apprise notification provider.
func NewProvider(host string, port int, token string, urls []string, useSSL bool) *Provider {
	scheme := "http"
	if useSSL {
		scheme = "https"
	}

	// host may carry a reverse-proxy sub-path ("example.com/gotify").
	hostOnly, subPath, _ := strings.Cut(host, "/")

	baseURL := fmt.Sprintf("%s://%s:%d", scheme, hostOnly, port)
	if subPath = strings.Trim(subPath, "/"); subPath != "" {
		baseURL = logger.JoinStrings(baseURL, "/", subPath)
	}

	config := base.ClientConfig{
		Name:                    "apprise",
		BaseURL:                 baseURL,
		Timeout:                 30 * time.Second,
		AuthType:                base.AuthNone,
		RateLimitCalls:          10000, // 10000 calls per hour
		RateLimitSeconds:        3600,  // 1 hour
		RateLimitPer24h:         100000,
		CircuitBreakerThreshold: 5,
		CircuitBreakerTimeout:   60 * time.Second,
		MaxRetries:              3,
		RetryBackoff:            2 * time.Second,
	}

	return &Provider{
		BaseClient: base.NewBaseClient(config),
		host:       host,
		port:       port,
		token:      token,
		baseURL:    baseURL,
		urls:       urls,
		useSSL:     useSSL,
	}
}

// GetProviderType returns the provider type.
func (*Provider) GetProviderType() apiexternal_v2.NotificationProviderType {
	return apiexternal_v2.NotificationApprise
}

// GetProviderName returns the provider name.
func (*Provider) GetProviderName() string {
	return "apprise"
}

// SendNotification sends a notification via Apprise.
func (p *Provider) SendNotification(
	ctx context.Context,
	request apiexternal_v2.NotificationRequest,
) (*apiexternal_v2.NotificationResponse, error) {
	// Check for dynamic credentials in Options
	useBaseURL := p.baseURL

	appriseReq := appriseNotifyRequest{
		Title:  request.Title,
		Body:   request.Message,
		Type:   mapPriorityToType(int(request.Priority)),
		Format: "text",
	}

	// Use configured URLs or ones from options
	urls := p.urls
	if request.Options != nil {
		// Override base URL if provided (for dynamic server selection)
		if serverURL, ok := request.Options["server_url"]; ok && serverURL != "" {
			useBaseURL = serverURL
		}

		if optURLs, ok := request.Options["urls"]; ok {
			urls = splitURLs(optURLs)
		}

		if tag, ok := request.Options["tag"]; ok {
			appriseReq.Tag = tag
		}

		if format, ok := request.Options["format"]; ok {
			appriseReq.Format = format
		}
	}

	// With a persistent config key the server holds the target URLs (optionally
	// filtered by tag), so the request needs none.
	if len(urls) == 0 && p.token == "" {
		return nil, errors.New("no notification URLs configured")
	}

	appriseReq.URLs = urls

	jsonData, err := json.Marshal(appriseReq)
	if err != nil {
		return nil, errors.New(logger.JoinStrings("failed to marshal request: ", err.Error()))
	}

	endpoint := "/notify"
	if p.token != "" {
		endpoint = "/notify/" + p.token
	}

	// If useBaseURL differs from p.baseURL, construct full URL as endpoint
	fullEndpoint := endpoint
	if useBaseURL != p.baseURL {
		fullEndpoint = logger.JoinStrings(useBaseURL, endpoint)
	}

	// Use BaseClient's MakeRequest with custom response handler
	var appriseResponse apiexternal_v2.NotificationResponse

	err = p.MakeRequestWithHeaders(
		ctx,
		"POST",
		fullEndpoint,
		bytes.NewReader(jsonData),
		nil,
		func(resp *http.Response) error {
			body, readErr := io.ReadAll(resp.Body)
			if readErr != nil {
				return errors.New(logger.JoinStrings("failed to read response: ", readErr.Error()))
			}

			if resp.StatusCode != http.StatusOK {
				appriseResponse = apiexternal_v2.NotificationResponse{
					Success:   false,
					Timestamp: time.Now(),
					Provider:  "apprise",
					Error:     fmt.Sprintf("HTTP %d: %s", resp.StatusCode, string(body)),
				}

				return errors.New(
					logger.JoinStrings(
						"apprise request failed with status ",
						strconv.Itoa(resp.StatusCode),
					),
				)
			}

			appriseResponse = apiexternal_v2.NotificationResponse{
				Success:   true,
				Timestamp: time.Now(),
				Provider:  "apprise",
			}

			return nil
		},
		map[string]string{"Content-Type": "application/json"},
	)

	return &appriseResponse, err
}

// TestConnection validates the Apprise server connectivity.
func (p *Provider) TestConnection(ctx context.Context) error {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		logger.JoinStrings(p.baseURL, "/"),
		nil,
	)
	if err != nil {
		return errors.New(logger.JoinStrings("failed to create request: ", err.Error()))
	}

	resp, err := p.BaseClient.GetHTTPClient().Do(req)
	if err != nil {
		return errors.New(logger.JoinStrings("request failed: ", err.Error()))
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusMethodNotAllowed {
		return errors.New(
			logger.JoinStrings(
				"apprise health check failed with status ",
				strconv.Itoa(resp.StatusCode),
			),
		)
	}

	return nil
}

// splitURLs splits a comma-separated URL list, trimming entries and dropping
// empty ones.
func splitURLs(list string) []string {
	parts := strings.Split(list, ",")

	out := make([]string, 0, len(parts))
	for partIndex := range parts {
		if u := strings.TrimSpace(parts[partIndex]); u != "" {
			out = append(out, u)
		}
	}

	return out
}

// mapPriorityToType converts priority to Apprise notification type.
func mapPriorityToType(priority int) string {
	switch priority {
	case 2:
		return "failure" // Emergency
	case 1:
		return "warning" // High
	case 0:
		return "info" // Normal
	case -1:
		return "success" // Low
	default:
		return "info"
	}
}

//
// Internal types
//

type appriseNotifyRequest struct {
	URLs   []string `json:"urls,omitempty"`
	Title  string   `json:"title,omitempty"`
	Body   string   `json:"body"`
	Type   string   `json:"type,omitempty"`
	Tag    string   `json:"tag,omitempty"`
	Format string   `json:"format,omitempty"`
}
