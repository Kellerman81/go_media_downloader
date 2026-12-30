package sabnzbd

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/goccy/go-json"
)

type sabHistoryResult struct {
	History struct {
		Slots []struct {
			NzoID       string `json:"nzo_id"`
			Name        string `json:"name"`
			Status      string `json:"status"`
			FailMessage string `json:"fail_message"`
		} `json:"slots"`
	} `json:"history"`
}

func (p *Provider) getJSON(ctx context.Context, params url.Values, target any) error {
	params.Set("output", "json")
	params.Set("apikey", p.apiKey)

	resp, err := p.makeRequest(ctx, params)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return p.handleHTTPError(resp)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	// SABnzbd rejects a wrong API key with HTTP 200 and {"status": false,
	// "error": "API Key Incorrect"}: decoded as is, that is an empty queue,
	// and every tracked download would drift to removed.
	var fail struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &fail) == nil && fail.Error != "" {
		return errors.New(logger.JoinStrings("sabnzbd: ", fail.Error))
	}

	return json.Unmarshal(body, target)
}

// historyState maps a SABnzbd history status. Anything not finished is
// post-processing (verifying, repairing, extracting, ...).
func historyState(status string) string {
	switch strings.ToLower(status) {
	case "completed":
		return apiexternal_v2.DownloadCompleted
	case "failed":
		return apiexternal_v2.DownloadFailed
	}

	return apiexternal_v2.DownloadDownloading
}

// DownloadStates implements apiexternal_v2.DownloadStateLister with the
// queue and the last 500 history entries, keyed by nzo_id.
func (p *Provider) DownloadStates(
	ctx context.Context,
) (map[string]apiexternal_v2.DownloadState, error) {
	var queue sabQueueResult
	if err := p.getJSON(ctx, url.Values{"mode": {"queue"}, "limit": {"500"}}, &queue); err != nil {
		return nil, err
	}

	var history sabHistoryResult
	if err := p.getJSON(
		ctx,
		url.Values{"mode": {"history"}, "limit": {"500"}},
		&history,
	); err != nil {
		return nil, err
	}

	out := make(
		map[string]apiexternal_v2.DownloadState,
		len(queue.Queue.Slots)+len(history.History.Slots),
	)

	slots := queue.Queue.Slots
	for slotIndex := range slots {
		slot := slots[slotIndex]
		t := p.convertSlotToTorrentInfo(slot)

		state := apiexternal_v2.DownloadQueued
		if strings.EqualFold(slot.Status, "downloading") {
			state = apiexternal_v2.DownloadDownloading
		}

		apiexternal_v2.PutState(out, slot.NzoID, apiexternal_v2.DownloadState{
			Name: slot.Filename, State: state, Progress: t.Progress,
		})
	}

	items := history.History.Slots
	for itemIndex := range items {
		slot := items[itemIndex]
		s := apiexternal_v2.DownloadState{
			Name:    slot.Name,
			State:   historyState(slot.Status),
			Message: slot.FailMessage,
		}
		if s.State == apiexternal_v2.DownloadCompleted {
			s.Progress = 100
		}

		apiexternal_v2.PutState(out, slot.NzoID, s)
	}

	return out, nil
}

// RemoveDownload implements apiexternal_v2.DownloadRemover: the job is
// deleted from the queue and the history, so failed jobs go too. Both are
// asked: SABnzbd answers a queue delete of an unknown id with status true
// as well, so stopping there never reached a failed job in the history.
func (p *Provider) RemoveDownload(ctx context.Context, id string, deleteData bool) error {
	var (
		errs []error
		ok   bool
	)

	modes := []string{"queue", "history"}
	for modeIndex := range modes {
		var res sabBasicResult
		if err := p.getJSON(ctx, url.Values{
			"mode": {modes[modeIndex]}, "name": {"delete"}, "value": {id},
			"del_files": {strconv.Itoa(boolInt(deleteData))},
		}, &res); err != nil {
			errs = append(errs, err)
			continue
		}

		ok = ok || res.Status
	}

	if ok {
		return nil
	}

	if len(errs) > 0 {
		return errors.Join(errs...)
	}

	return errors.New("sabnzbd: job not found")
}

func boolInt(b bool) int {
	if b {
		return 1
	}

	return 0
}

// sabPaused is the SABnzbd priority that adds a job paused.
const sabPaused = -2

// AddNZBURL adds the NZB at nzbURL as name and returns its nzo_id. SABnzbd
// has no separate paused flag: a paused job is added with priority -2,
// which replaces the configured priority.
func (p *Provider) AddNZBURL(
	ctx context.Context,
	nzbURL, category, name string,
	priority int,
	paused bool,
) (string, error) {
	if paused {
		priority = sabPaused
	}

	return p.AddNZBNamed(ctx, nzbURL, category, name, priority)
}
