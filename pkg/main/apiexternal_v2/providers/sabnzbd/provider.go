package sabnzbd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/goccy/go-json"
)

//
// SABnzbd API response structures
//

type sabAddResult struct {
	Status bool     `json:"status"`
	NzoIDs []string `json:"nzo_ids"`
	Error  string   `json:"error"`
}

type sabBasicResult struct {
	Status bool `json:"status"`
}

// sabStatusResult is a queue response as GetStatus reads it: Error is set
// (and Queue absent) when SABnzbd rejects the API key.
type sabStatusResult struct {
	Queue *struct {
		Version string `json:"version"`
	} `json:"queue"`
	Error string `json:"error"`
}

type sabQueueResult struct {
	Queue sabQueue `json:"queue"`
}

type sabQueue struct {
	Status        string         `json:"status"`
	SpeedLimit    string         `json:"speedlimit"`
	SpeedLimitAbs string         `json:"speedlimit_abs"`
	Paused        bool           `json:"paused"`
	NoOfSlots     int            `json:"noofslots"`
	DiskSpace1    string         `json:"diskspace1"`
	DiskSpace2    string         `json:"diskspace2"`
	TimeLeft      string         `json:"timeleft"`
	MB            string         `json:"mb"`
	MBLeft        string         `json:"mbleft"`
	KBPerSec      string         `json:"kbpersec"`
	Slots         []sabQueueSlot `json:"slots"`
}

type sabQueueSlot struct {
	Status     string      `json:"status"`
	Index      int         `json:"index"`
	ETA        string      `json:"eta"`
	TimeLeft   string      `json:"timeleft"`
	AvgAge     string      `json:"avg_age"`
	Script     string      `json:"script"`
	MsgID      string      `json:"msgid"`
	Verbosity  string      `json:"verbosity"`
	MB         string      `json:"mb"`
	MBLeft     string      `json:"mbleft"`
	Filename   string      `json:"filename"`
	Priority   sabPriority `json:"priority"`
	Cat        string      `json:"cat"`
	KBPerSec   string      `json:"kbpersec"`
	Size       string      `json:"size"`
	SizeLeft   string      `json:"sizeleft"`
	Percentage string      `json:"percentage"`
	NzoID      string      `json:"nzo_id"`
}

// sabPriority accepts a queue slot's priority both as a JSON string (older
// SABnzbd) and as a number (SABnzbd 5 sends "priority":0).
type sabPriority string

func (p *sabPriority) UnmarshalJSON(b []byte) error {
	*p = sabPriority(strings.Trim(string(b), `"`))
	return nil
}

//
// Provider Implementation
//

// Provider implements the DownloadProvider interface for SABnzbd
type Provider struct {
	*base.BaseClient
	host    string
	port    int
	apiKey  string
	baseURL string
}

// NewProvider creates a new SABnzbd download provider. urlBase is an optional
// reverse-proxy sub-path ("/sabnzbd") in front of the /api endpoint.
func NewProvider(
	host string,
	port int,
	apiKey string,
	useSSL bool,
	urlBase string,
) (*Provider, error) {
	if apiKey == "" {
		return nil, errors.New("SABnzbd requires an API key")
	}

	if port == 0 {
		port = 8080 // Default SABnzbd port
	}

	// Build base URL
	scheme := "http"
	if useSSL {
		scheme = "https"
	}

	baseURL := fmt.Sprintf("%s://%s:%d%s/api", scheme, host, port, strings.TrimSuffix(urlBase, "/"))

	config := base.ClientConfig{
		Name:                    "sabnzbd",
		BaseURL:                 baseURL,
		Timeout:                 30 * time.Second,
		AuthType:                base.AuthNone, // Uses API key in URL params
		APIKey:                  apiKey,
		CircuitBreakerThreshold: 5,
		CircuitBreakerTimeout:   60 * time.Second,
		MaxRetries:              3,
		RetryBackoff:            2 * time.Second,
	}

	return &Provider{
		BaseClient: base.NewBaseClient(config),
		host:       host,
		port:       port,
		apiKey:     apiKey,
		baseURL:    baseURL,
	}, nil
}

// GetProviderType returns the download provider type
func (p *Provider) GetProviderType() apiexternal_v2.DownloadProviderType {
	return apiexternal_v2.DownloadProviderSABnzbd
}

// GetProviderName returns the provider name
func (p *Provider) GetProviderName() string {
	return "sabnzbd"
}

// GetTorrentInfo retrieves information about a specific NZB download
func (p *Provider) GetTorrentInfo(
	ctx context.Context,
	hash string,
) (*apiexternal_v2.TorrentInfo, error) {
	// Get all downloads and find the specific one
	list, err := p.ListTorrents(ctx, "")
	if err != nil {
		return nil, err
	}

	torrents := list.Torrents
	for torrentIndex := range torrents {
		torrent := torrents[torrentIndex]
		if torrent.Hash == hash {
			return &torrent, nil
		}
	}

	return nil, errors.New(logger.JoinStrings("download not found: ", hash))
}

// ListTorrents lists all NZB downloads in the queue
func (p *Provider) ListTorrents(
	ctx context.Context,
	filter string,
) (*apiexternal_v2.TorrentListResponse, error) {
	params := url.Values{
		"mode":   {"queue"},
		"output": {"json"},
		"apikey": {p.apiKey},
	}

	resp, err := p.makeRequest(ctx, params)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, p.handleHTTPError(resp)
	}

	var queueResult sabQueueResult
	if err := json.NewDecoder(resp.Body).Decode(&queueResult); err != nil {
		return nil, errors.New(
			logger.JoinStrings("failed to decode SABnzbd queue response: ", err.Error()),
		)
	}

	torrents := make([]apiexternal_v2.TorrentInfo, 0, len(queueResult.Queue.Slots))
	slots := queueResult.Queue.Slots
	for slotIndex := range slots {
		slot := slots[slotIndex]
		torrent := p.convertSlotToTorrentInfo(slot)
		torrents = append(torrents, torrent)
	}

	return &apiexternal_v2.TorrentListResponse{
		Torrents: torrents,
		Total:    len(torrents),
	}, nil
}

// PauseTorrent pauses a download
func (p *Provider) PauseTorrent(ctx context.Context, hash string) error {
	params := url.Values{
		"mode":   {"queue"},
		"name":   {"pause"},
		"value":  {hash},
		"output": {"json"},
		"apikey": {p.apiKey},
	}

	resp, err := p.makeRequest(ctx, params)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return p.handleHTTPError(resp)
	}

	var result sabBasicResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return errors.New(logger.JoinStrings("failed to decode SABnzbd response: ", err.Error()))
	}

	if !result.Status {
		return errors.New("SABnzbd pause failed")
	}

	logger.Logtype(logger.StatusDebug, 1).
		Str("provider", p.GetProviderName()).
		Str("hash", hash).
		Msg("Download paused")

	return nil
}

// ResumeTorrent resumes a download
func (p *Provider) ResumeTorrent(ctx context.Context, hash string) error {
	params := url.Values{
		"mode":   {"queue"},
		"name":   {"resume"},
		"value":  {hash},
		"output": {"json"},
		"apikey": {p.apiKey},
	}

	resp, err := p.makeRequest(ctx, params)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return p.handleHTTPError(resp)
	}

	var result sabBasicResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return errors.New(logger.JoinStrings("failed to decode SABnzbd response: ", err.Error()))
	}

	if !result.Status {
		return errors.New("SABnzbd resume failed")
	}

	logger.Logtype(logger.StatusDebug, 1).
		Str("provider", p.GetProviderName()).
		Str("hash", hash).
		Msg("Download resumed")

	return nil
}

// RemoveTorrent removes a download from the queue
func (p *Provider) RemoveTorrent(ctx context.Context, hash string, deleteFiles bool) error {
	params := url.Values{
		"mode":   {"queue"},
		"name":   {"delete"},
		"value":  {hash},
		"output": {"json"},
		"apikey": {p.apiKey},
	}

	// Note: SABnzbd automatically manages files, deleteFiles parameter is ignored

	resp, err := p.makeRequest(ctx, params)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return p.handleHTTPError(resp)
	}

	var result sabBasicResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return errors.New(logger.JoinStrings("failed to decode SABnzbd response: ", err.Error()))
	}

	if !result.Status {
		return errors.New("SABnzbd remove failed")
	}

	logger.Logtype(logger.StatusDebug, 1).
		Str("provider", p.GetProviderName()).
		Str("hash", hash).
		Bool("delete_files", deleteFiles).
		Msg("Download removed")

	return nil
}

// GetStatus retrieves the download client status. It queries the queue
// (limit 1) rather than mode=version: SABnzbd answers version without
// checking the API key, so a wrong key looked "connected". A key problem
// comes back as HTTP 200 with {"status": false, "error": "API Key Incorrect"}.
func (p *Provider) GetStatus(ctx context.Context) (*apiexternal_v2.DownloadClientStatus, error) {
	params := url.Values{
		"mode":   {"queue"},
		"start":  {"0"},
		"limit":  {"1"},
		"output": {"json"},
		"apikey": {p.apiKey},
	}

	resp, err := p.makeRequest(ctx, params)
	if err != nil {
		return &apiexternal_v2.DownloadClientStatus{
			Connected: false,
			Message:   fmt.Sprintf("Failed to connect: %v", err),
		}, nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return &apiexternal_v2.DownloadClientStatus{
			Connected: false,
			Message:   fmt.Sprintf("HTTP error: %d", resp.StatusCode),
		}, nil
	}

	var result sabStatusResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return &apiexternal_v2.DownloadClientStatus{
			Connected: false,
			Message:   logger.JoinStrings("unexpected SABnzbd response: ", err.Error()),
		}, nil
	}

	if result.Error != "" {
		return &apiexternal_v2.DownloadClientStatus{
			Connected: false,
			Message:   logger.JoinStrings("SABnzbd error: ", result.Error),
		}, nil
	}

	if result.Queue == nil {
		return &apiexternal_v2.DownloadClientStatus{
			Connected: false,
			Message:   "unexpected SABnzbd response: no queue data",
		}, nil
	}

	return &apiexternal_v2.DownloadClientStatus{
		Connected: true,
		Message:   "Connected to SABnzbd",
		Version:   result.Queue.Version,
	}, nil
}

// TestConnection tests the connection to SABnzbd
func (p *Provider) TestConnection(ctx context.Context) error {
	status, err := p.GetStatus(ctx)
	if err != nil {
		return errors.New(logger.JoinStrings("connection test failed: ", err.Error()))
	}

	if !status.Connected {
		return errors.New(logger.JoinStrings("not connected: ", status.Message))
	}

	return nil
}

//
// Helper Methods
//

// GetHTTPClient returns an HTTP client for this provider
func (p *Provider) GetHTTPClient() *http.Client {
	return &http.Client{Timeout: 30 * time.Second}
}

// makeRequest makes an HTTP request to the SABnzbd API
func (p *Provider) makeRequest(ctx context.Context, params url.Values) (*http.Response, error) {
	requestURL := logger.JoinStrings(p.baseURL, "?", params.Encode())

	headers := map[string]string{
		"User-Agent": "apiexternal_v2/1.0",
		"Accept":     "application/json",
	}

	var rawResp *http.Response
	err := p.MakeRequestWithHeaders(
		ctx,
		http.MethodGet,
		requestURL,
		nil,
		nil,
		func(resp *http.Response) error {
			// base.BaseClient closes resp.Body via a deferred call as soon
			// as this callback returns - since this function hands the
			// *http.Response back to its own caller instead of reading it
			// here, every field access to resp.Body afterward was reading
			// an already-closed body. Buffer it into a fresh,
			// independently-closable reader before returning.
			bodyBytes, readErr := io.ReadAll(resp.Body)
			if readErr != nil {
				return readErr
			}

			resp.Body = io.NopCloser(bytes.NewReader(bodyBytes))
			rawResp = resp

			return nil
		},
		headers,
	)
	if err != nil {
		return nil, errors.New(logger.JoinStrings("request failed: ", err.Error()))
	}

	return rawResp, nil
}

// convertSlotToTorrentInfo converts SABnzbd queue slot to TorrentInfo
func (p *Provider) convertSlotToTorrentInfo(slot sabQueueSlot) apiexternal_v2.TorrentInfo {
	torrent := apiexternal_v2.TorrentInfo{
		Hash: slot.NzoID,
		Name: slot.Filename,
	}

	// Convert status
	switch strings.ToLower(slot.Status) {
	case "downloading":
		torrent.State = "downloading"
	case "paused":
		torrent.State = "paused"
	case "queued":
		torrent.State = "queued"
	case "completed":
		torrent.State = "completed"
	default:
		torrent.State = slot.Status
	}

	// Parse size and progress
	if size, err := strconv.ParseFloat(slot.MB, 64); err == nil {
		torrent.Size = int64(size * 1024 * 1024) // Convert MB to bytes
	}

	if left, err := strconv.ParseFloat(slot.MBLeft, 64); err == nil {
		if torrent.Size > 0 {
			downloaded := torrent.Size - int64(left*1024*1024)
			torrent.Downloaded = downloaded
			torrent.Progress = float64(downloaded) / float64(torrent.Size) * 100
		}
	}

	// Parse speed (in KB/s)
	if speed, err := strconv.ParseFloat(slot.KBPerSec, 64); err == nil {
		torrent.DownloadSpeed = int64(speed * 1024) // Convert to bytes per second
	}

	// Parse ETA
	if slot.TimeLeft != "" && slot.TimeLeft != "0:00:00" {
		if eta := p.parseTimeLeft(slot.TimeLeft); eta > 0 {
			torrent.ETA = eta
		}
	}

	// Set priority
	if priority, err := strconv.Atoi(string(slot.Priority)); err == nil {
		torrent.Priority = priority
	}

	// Set category as label
	torrent.Label = slot.Cat

	// Parse dates (SABnzbd doesn't provide add date in queue)
	torrent.AddedDate = time.Now()

	return torrent
}

// parseTimeLeft converts SABnzbd time format (HH:MM:SS) to seconds
func (p *Provider) parseTimeLeft(timeLeft string) int {
	parts := strings.Split(timeLeft, ":")
	if len(parts) != 3 {
		return 0
	}

	hours, _ := strconv.Atoi(parts[0])
	minutes, _ := strconv.Atoi(parts[1])
	seconds, _ := strconv.Atoi(parts[2])

	return hours*3600 + minutes*60 + seconds
}

// handleHTTPError converts HTTP errors to meaningful error messages
func (p *Provider) handleHTTPError(resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return errors.New("invalid API key")
	case http.StatusTooManyRequests:
		return errors.New("rate limit exceeded")
	case http.StatusNotFound:
		return errors.New("endpoint not found")
	case http.StatusBadRequest:
		return errors.New("invalid request")
	default:
		return errors.New(logger.JoinStrings("HTTP error ", strconv.Itoa(resp.StatusCode)))
	}
}

// AddNZB adds an NZB download to SABnzbd
//
// This is a SABnzbd-specific method not in the DownloadProvider interface,
// but useful for clients that need direct NZB support
func (p *Provider) AddNZB(ctx context.Context, nzbURL, category string, priority int) error {
	_, err := p.AddNZBNamed(ctx, nzbURL, category, "", priority)

	return err
}

// AddNZBNamed is AddNZB with an optional SABnzbd job name (the addurl
// "nzbname" parameter); an empty name lets SABnzbd derive it from the NZB.
func (p *Provider) AddNZBNamed(
	ctx context.Context,
	nzbURL, category, nzbName string,
	priority int,
) (string, error) {
	params := url.Values{
		"mode":   {"addurl"},
		"name":   {nzbURL},
		"output": {"json"},
		"apikey": {p.apiKey},
	}

	if category != "" {
		params.Set("cat", category)
	}

	if nzbName != "" {
		params.Set("nzbname", nzbName)
	}

	// SABnzbd priorities: -2 paused, -1 low, 0 normal, 1 high, 2 force.
	// The downloader config's priority defaults to 0 and cannot tell "unset"
	// from "normal", so 0 is treated as unset and the parameter is left out,
	// letting the category's priority apply. Out-of-range values are not sent.
	if priority != 0 && priority >= -2 && priority <= 2 {
		params.Set("priority", strconv.Itoa(priority))
	}

	resp, err := p.makeRequest(ctx, params)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", p.handleHTTPError(resp)
	}

	var result sabAddResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", errors.New(
			logger.JoinStrings("failed to decode SABnzbd response: ", err.Error()),
		)
	}

	if !result.Status {
		return "", errors.New(logger.JoinStrings("SABnzbd add failed: ", result.Error))
	}

	logger.Logtype(logger.StatusDebug, 1).
		Str("provider", p.GetProviderName()).
		Str("url", nzbURL).
		Strs("nzo_ids", result.NzoIDs).
		Msg("NZB added successfully")

	if len(result.NzoIDs) == 0 {
		return "", nil
	}

	return result.NzoIDs[0], nil
}

// DownloadDir is the folder SABnzbd puts finished downloads of the category
// in, as SABnzbd sees it: the category's folder (relative ones below the
// completed folder), else the completed folder. A relative completed folder
// is relative to SABnzbd's own base folder and returned as is.
func (p *Provider) DownloadDir(ctx context.Context, category string) (string, error) {
	resp, err := p.makeRequest(
		ctx,
		url.Values{"mode": {"get_config"}, "output": {"json"}, "apikey": {p.apiKey}},
	)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var result struct {
		Error  string `json:"error"`
		Config struct {
			Misc struct {
				CompleteDir string `json:"complete_dir"`
			} `json:"misc"`
			Categories []sabCategory `json:"categories"`
		} `json:"config"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", errors.New(logger.JoinStrings("unexpected SABnzbd response: ", err.Error()))
	}

	if result.Error != "" {
		return "", errors.New(logger.JoinStrings("SABnzbd error: ", result.Error))
	}

	return sabCategoryDir(result.Config.Misc.CompleteDir, category, result.Config.Categories), nil
}

type sabCategory struct {
	Name string `json:"name"`
	Dir  string `json:"dir"`
}

func sabCategoryDir(complete, category string, cats []sabCategory) string {
	complete = strings.TrimRight(complete, `/\`)

	for catIndex := range cats {
		c := cats[catIndex]
		if category == "" || !strings.EqualFold(c.Name, category) || c.Dir == "" {
			continue
		}

		if strings.HasPrefix(c.Dir, "/") || strings.Contains(c.Dir, `:\`) {
			return c.Dir
		}

		return logger.JoinStrings(complete, "/", c.Dir)
	}

	return complete
}
