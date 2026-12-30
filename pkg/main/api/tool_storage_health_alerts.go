package api

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
)

// The scheduled storage check (Scheduled Jobs: "Check Storage", every
// interval_storage_check): free space and reachability of the media groups'
// folders, announced to the admins (event storage_alert) when a folder
// gets worse or fine again, and once a day while problems stay.

const (
	storageCheckJob     = "CheckStorage"
	storageAlertRepeat  = 24 * time.Hour
	storageHealthAdmURL = "/admin/storage-health"
)

func init() {
	utils.RegisterGlobalJob(storageCheckJob, func(context.Context) error {
		runStorageCheck(time.Now())

		return nil
	})
}

// storageAlertState is what was announced last: the status of each folder
// with a problem, and when.
type storageAlertState struct {
	mu     sync.Mutex
	status map[string]string
	sent   time.Time
}

var storageAlerts = &storageAlertState{status: make(map[string]string)}

// update takes a check's folders and returns the ones with a problem and
// the ones fine again, and whether to announce: a new or changed problem,
// a folder fine again, or problems unchanged for storageAlertRepeat.
// A folder whose problem is muted (its incident, see muted) is left out
// of the problems and never triggers an announcement; it is announced
// again when it is fine again.
func (s *storageAlertState) update(
	paths []StoragePathInfo,
	now time.Time,
	muted func(StoragePathInfo) bool,
) ([]StoragePathInfo, []string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var (
		problems  []StoragePathInfo
		recovered []string
		changed   bool
	)

	current := make(map[string]string)

	for pathIndex := range paths {
		p := paths[pathIndex]
		switch p.Status {
		case "warning", "critical", "error":
			current[p.Path] = p.Status

			if muted != nil && muted(p) {
				s.status[p.Path] = p.Status

				continue
			}

			problems = append(problems, p)
			changed = changed || s.status[p.Path] != p.Status

		default:
			if s.status[p.Path] != "" {
				recovered = append(recovered, p.Path)
			}
		}
	}

	slices.Sort(recovered)

	announce := changed || len(recovered) > 0 ||
		(len(problems) > 0 && now.Sub(s.sent) >= storageAlertRepeat)
	if announce {
		s.status = current
		if len(problems) > 0 {
			s.sent = now
		}
	}

	return problems, recovered, announce
}

// runStorageCheck checks the folders and announces what changed.
func runStorageCheck(now time.Time) {
	g := config.GetSettingsGeneral()

	res := performStorageHealthCheck(true, false, false, false,
		float64(g.StorageLowSpacePercent), float64(g.StorageCriticalSpacePercent), 0)

	incidentStorageCheck(res.PathsDetails, now)

	problems, recovered, announce := storageAlerts.update(
		res.PathsDetails,
		now,
		func(p StoragePathInfo) bool {
			return incidents.muted(incidentStorage, p.Path, storageSeverity(p.Status))
		},
	)
	if !announce {
		return
	}

	title, message := storageAlertText(problems, recovered)

	lines := make([]string, 0, len(problems))
	for problemIndex := range problems {
		p := problems[problemIndex]

		lines = append(
			lines,
			logger.JoinStrings(p.Path, ": ", adminNotificationText(storageProblem(p))),
		)
	}

	logger.Logtype("info", 0).
		Int("problems", len(problems)).
		Int("recovered", len(recovered)).
		Msg("Storage alert")

	providers.NotifyAdmins(providers.AdminEventStorage, providers.AdminMessage{
		Title:      adminNotificationText(title),
		Message:    adminNotificationText(message),
		Link:       storageHealthAdmURL,
		MailKind:   providers.AdminEventStorage,
		MailFields: map[string]any{"Problems": lines, "Fine": recovered},
	})
}

// storageSeverity is the incident severity of a folder's status: warning
// for low space, critical for critical space or not reachable.
func storageSeverity(status string) string {
	if status == "warning" {
		return "warning"
	}

	return "critical"
}

// storageProblem says what is wrong with a folder.
func storageProblem(p StoragePathInfo) string {
	switch p.Status {
	case "error":
		return logger.JoinStrings(t("not reachable"), " (", p.ErrorMessage, ")")
	case "critical":
		return tf("%s free (critical)", fmt.Sprintf("%.1f %%", p.FreePercent))
	default:
		return tf("%s free (low)", fmt.Sprintf("%.1f %%", p.FreePercent))
	}
}

// storageAlertText is the title and lines of an announcement.
func storageAlertText(problems []StoragePathInfo, recovered []string) (string, string) {
	lines := make([]string, 0, len(problems)+len(recovered))

	for problemIndex := range problems {
		p := problems[problemIndex]

		lines = append(lines, logger.JoinStrings(p.Path, ": ", storageProblem(p)))
	}

	for recoveredIndex := range recovered {
		p := recovered[recoveredIndex]

		lines = append(lines, tf("%s: fine again", p))
	}

	title := t("Storage: all folders fine again")
	if len(problems) > 0 {
		title = tf("Storage: %d folders need attention", len(problems))
	}

	return title, logger.JoinStringsSep(lines, "\n")
}
