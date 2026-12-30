package cloudbackup

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// The remotes of rclone's config file, set up from the web interface:
// rclone describes its storage types and their settings (config
// providers); config create writes a remote with them, passwords
// obscured.

// ConfigFile is the rclone config file the backups use and the remotes
// are written to: rclone_config, else config/rclone.conf next to the
// program's config when it exists or rclone has no file of its own yet,
// else rclone's default ("").
func ConfigFile() string {
	if g := config.GetSettingsGeneral(); g != nil && strings.TrimSpace(g.RcloneConfig) != "" {
		return strings.TrimSpace(g.RcloneConfig)
	}

	own := filepath.Join(filepath.Dir(config.Configfile), "rclone.conf")
	if _, err := os.Stat(own); err == nil || !rcloneDefaultExists() {
		return own
	}

	return ""
}

// rcloneDefaults remembers per rclone program whether its default config
// file exists (asked once: rclone config file).
var rcloneDefaults sync.Map

func rcloneDefaultExists() bool {
	exe := Executable()
	if v, ok := rcloneDefaults.Load(exe); ok {
		if exists, ok := v.(bool); ok {
			return exists
		}
	}

	out, err := runRcloneArgs(context.Background(), "config", "file")
	exists := err == nil && !bytes.Contains(out, []byte("doesn't exist"))

	if err == nil {
		rcloneDefaults.Store(exe, exists)
	}

	return exists
}

// Option is a setting of a storage type.
type Option struct {
	Name       string          `json:"Name"`
	Help       string          `json:"Help"`
	Provider   string          `json:"Provider"`
	Default    any             `json:"Default"`
	Required   bool            `json:"Required"`
	IsPassword bool            `json:"IsPassword"`
	Advanced   bool            `json:"Advanced"`
	Exclusive  bool            `json:"Exclusive"`
	Sensitive  bool            `json:"Sensitive"`
	Hide       int             `json:"Hide"`
	Examples   []OptionExample `json:"Examples"`
}

// OptionExample is one of the suggested values of an option.
type OptionExample struct {
	Value    string `json:"Value"`
	Help     string `json:"Help"`
	Provider string `json:"Provider"`
}

// ForProvider reports whether the option applies to a provider of the
// type (S3: AWS, Minio, ...): its Provider is empty, lists it, or starts
// with "!" and doesn't.
func (o *Option) ForProvider(provider string) bool {
	return ProviderMatches(o.Provider, provider)
}

// ProviderMatches reports whether a provider list of rclone ("AWS,Minio",
// "!AWS", "" all) takes a provider.
func ProviderMatches(list, provider string) bool {
	if list == "" {
		return true
	}

	not := strings.HasPrefix(list, "!")
	in := slices.Contains(strings.Split(strings.TrimPrefix(list, "!"), ","), provider)

	return in != not
}

// DefaultString is the option's default as text ("" none).
func (o *Option) DefaultString() string {
	switch v := o.Default.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		if v {
			return "true"
		}

		return "false"

	case float64:
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%f", v), "0"), ".")
	}

	return ""
}

// Provider is a storage type of rclone (s3, drive, sftp, ...).
type Provider struct {
	Name        string   `json:"Name"`
	Description string   `json:"Description"`
	Prefix      string   `json:"Prefix"`
	Options     []Option `json:"Options"`
}

// OAuth reports whether the type logs in through a browser: it has a
// token setting (rclone authorize).
func (p *Provider) OAuth() bool {
	return slices.ContainsFunc(p.Options, func(o Option) bool { return o.Name == "token" })
}

// Option is a setting of the type by name, nil when it has none.
func (p *Provider) Option(name string) *Option {
	for optionIndex := range p.Options {
		if p.Options[optionIndex].Name == name {
			return &p.Options[optionIndex]
		}
	}

	return nil
}

var providerCache struct {
	sync.Mutex
	exe  string
	list []Provider
}

// Providers are rclone's storage types, sorted by name (asked once per
// rclone program).
func Providers(ctx context.Context) ([]Provider, error) {
	providerCache.Lock()
	defer providerCache.Unlock()

	exe := Executable()
	if providerCache.exe == exe && providerCache.list != nil {
		return providerCache.list, nil
	}

	out, err := runRcloneArgs(ctx, "config", "providers")
	if err != nil {
		return nil, err
	}

	var list []Provider

	if err := json.Unmarshal(out, &list); err != nil {
		return nil, fmt.Errorf("rclone config providers: %w", err)
	}

	slices.SortFunc(list, func(a, b Provider) int { return strings.Compare(a.Name, b.Name) })

	providerCache.exe, providerCache.list = exe, list

	return list, nil
}

// FindProvider is a storage type by name.
func FindProvider(ctx context.Context, name string) (*Provider, error) {
	list, err := Providers(ctx)
	if err != nil {
		return nil, err
	}

	for listIndex := range list {
		if list[listIndex].Name == name {
			return &list[listIndex], nil
		}
	}

	return nil, fmt.Errorf("rclone has no storage type %q", name)
}

// Remote is a remote of the config file.
type Remote struct {
	Name, Type string
}

// Remotes are the remotes of the config file, by name.
func Remotes(ctx context.Context) ([]Remote, error) {
	out, err := runRclone(ctx, "listremotes", "--long")
	if err != nil {
		return nil, err
	}

	var list []Remote

	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		name, typ, ok := strings.Cut(sc.Text(), ":")
		if ok && name != "" {
			list = append(list, Remote{Name: name, Type: strings.TrimSpace(typ)})
		}
	}

	slices.SortFunc(list, func(a, b Remote) int { return strings.Compare(a.Name, b.Name) })

	return list, nil
}

// remoteNameRe are the names the page creates: no spaces, nothing rclone
// or a shell would read as more.
var remoteNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

// ValidRemoteName reports whether a name can be created.
func ValidRemoteName(name string) bool {
	return remoteNameRe.MatchString(name)
}

// errRemoteName is the answer to an unusable name.
var errRemoteName = errors.New(
	"a remote name has letters, digits, '_', '.' and '-' (up to 64, starting with a letter or digit)",
)

// CreateRemote writes a remote of a type with its settings (only the
// type's own; empty ones left out) to the config file; passwords are
// obscured. An existing remote of the name is replaced. When rclone needs
// more (a browser login without a token), the half-made remote is removed
// again and the error says what is missing.
func CreateRemote(ctx context.Context, name, typ string, settings map[string]string) error {
	if !ValidRemoteName(name) {
		return errRemoteName
	}

	p, err := FindProvider(ctx, typ)
	if err != nil {
		return err
	}

	// Without a token rclone would start its browser login on the server.
	if p.OAuth() && strings.TrimSpace(settings["token"]) == "" {
		return fmt.Errorf(
			"%s logs in through a browser: run rclone authorize %q on a computer with a browser and paste the token",
			typ,
			typ,
		)
	}

	keys := make([]string, 0, len(settings))
	for settingKey, v := range settings {
		if strings.TrimSpace(v) != "" && p.Option(settingKey) != nil {
			keys = append(keys, settingKey)
		}
	}

	slices.Sort(keys)

	// "--" ends rclone's flags: a value starting with "-" stays a value.
	args := []string{"config", "create", "--non-interactive", "--obscure", "--", name, typ}
	for keyIndex := range keys {
		k := keys[keyIndex]

		args = append(args, k, strings.TrimSpace(settings[k]))
	}

	out, err := runRclone(ctx, args...)
	if err != nil {
		return err
	}

	// rclone may ask its own questions after saving (Google Drive: the
	// shared client_id warning, refresh the token?, Shared Drive?). They are
	// answered (answerQuestion) until it is done; a missing setting fails.
	for range 10 {
		var state rcloneState

		if json.Unmarshal(out, &state) != nil || (state.State == "" && state.Error == "") {
			return nil //nolint:nilerr // no question left (no JSON state): the remote is saved
		}

		answer, ok := answerQuestion(&state, settings)
		if !ok {
			_ = DeleteRemote(ctx, name)

			switch {
			case state.Error != "":
				return errors.New(state.Error)
			case state.Option != nil:
				help, _, _ := strings.Cut(state.Option.Help, "\n")

				return fmt.Errorf("rclone needs %s: %s", state.Option.Name, help)
			}

			return errors.New("rclone needs more settings for this storage")
		}

		out, err = runRclone(ctx, "config", "update", "--non-interactive", "--continue",
			"--state", state.State, "--result", answer, "--", name)
		if err != nil {
			_ = DeleteRemote(ctx, name)

			return err
		}
	}

	_ = DeleteRemote(ctx, name)

	return errors.New("rclone kept asking questions")
}

// rcloneState is what rclone config create/update answers in
// non-interactive mode when it has a question.
type rcloneState struct {
	State  string             `json:"State"`
	Error  string             `json:"Error"`
	Option *rcloneStateOption `json:"Option"`
}

type rcloneStateOption struct {
	Name       string `json:"Name"`
	Help       string `json:"Help"`
	DefaultStr string `json:"DefaultStr"`
}

// answerQuestion answers one of rclone's own config questions (named
// config_...): a value the form gave, else yes to the shared client_id when
// no own one is set (the token was made with it), no to refreshing a given
// token (that needs a browser), else rclone's default. ok is false for an
// error or a missing setting.
func answerQuestion(st *rcloneState, settings map[string]string) (string, bool) {
	if st.Error != "" || st.Option == nil || !strings.HasPrefix(st.Option.Name, "config_") {
		return "", false
	}

	if v := strings.TrimSpace(settings[st.Option.Name]); v != "" {
		return v, true
	}

	switch st.Option.Name {
	case "config_shared_client_id":
		return strconv.FormatBool(strings.TrimSpace(settings["client_id"]) == ""), true
	case "config_refresh_token":
		return "false", true
	}

	return st.Option.DefaultStr, true
}

// DeleteRemote removes a remote from the config file.
func DeleteRemote(ctx context.Context, name string) error {
	if !ValidRemoteName(name) {
		return errRemoteName
	}

	_, err := runRclone(ctx, "config", "delete", "--", name)

	return err
}

// TestRemote checks that rclone reaches a remote: it lists its top level.
func TestRemote(ctx context.Context, name string) error {
	if !ValidRemoteName(name) {
		return errRemoteName
	}

	_, err := runRclone(
		ctx,
		"lsjson",
		"--max-depth",
		"1",
		"--dirs-only",
		logger.JoinStrings(name, ":"),
	)

	return err
}
