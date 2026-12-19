package base

import (
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

func TestProviderLogKind(t *testing.T) {
	if got := NewBaseClient(ClientConfig{Name: "t"}).config.Kind; got != logger.ProviderOther {
		t.Errorf("kind outside a provider package = %q, want other", got)
	}

	if got := NewBaseClient(
		ClientConfig{Name: "t", Kind: logger.ProviderDownloader},
	).config.Kind; got != logger.ProviderDownloader {
		t.Errorf("explicit kind = %q, want downloader", got)
	}

	for name, want := range map[string]string{"tmdb": "metadata", "pushover": "notification", "sabnzbd": "downloader"} {
		if got := providerPackageKinds[name]; got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}
