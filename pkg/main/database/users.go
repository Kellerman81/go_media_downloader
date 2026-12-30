package database

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"golang.org/x/crypto/bcrypt"
)

// Web UI roles. Every role may view and play the media groups it is given;
// admins see everything and reach every page.
const (
	RoleAdmin          = "admin"
	RoleUser           = "user"           // view and play
	RoleSearchingUser  = "searchinguser"  // + search and download
	RoleRequestingUser = "requestinguser" // + request new media

	// RolePending is an account request from the login page: no password,
	// no login, until an admin approves it (ApproveAccountRequest).
	RolePending = "pending"
)

// Roles in the order the user page offers them.
var Roles = []string{RoleUser, RoleSearchingUser, RoleRequestingUser, RoleAdmin}

// Features an account may have besides viewing and playing (admins have
// all of them).
const (
	FeatureSearch        = "search"        // start searches and downloads
	FeatureRequest       = "request"       // request new media
	FeatureDownload      = "download"      // download media files
	FeatureRequestDelete = "requestdelete" // report files as wrong
	FeatureApps          = "apps"          // log in from apps and devices (WebDAV, Jellyfin, Subsonic, OPDS)
	FeatureUpload        = "upload"        // upload pictures into an album of its own, other files into upload_dir
	FeatureShare         = "share"         // create temporary share links of what it may see
	FeaturePhotoEdit     = "photoedit"     // save edited pictures and frames of live photos as new pictures
	FeaturePhotoInfo     = "photoinfo"     // see the place and camera of pictures
)

// Features in the order the user page offers them.
var Features = []string{
	FeatureSearch,
	FeatureRequest,
	FeatureDownload,
	FeatureRequestDelete,
	FeatureApps,
	FeatureUpload,
	FeatureShare,
	FeaturePhotoEdit,
	FeaturePhotoInfo,
}

// RoleFeatures are the features a role pre-sets; each can then be switched
// per account.
var RoleFeatures = map[string][]string{
	RoleUser:           {FeatureApps},
	RoleSearchingUser:  {FeatureSearch, FeatureApps},
	RoleRequestingUser: {FeatureRequest, FeatureApps},
	RoleAdmin:          Features,
}

// SystemAdmin is the row holding the built-in admin login's settings: it
// can't log in (no password matches "!") and isn't listed.
const SystemAdmin = "admin"

var (
	ErrUserExists   = errors.New("a user with this name already exists")
	ErrUserInvalid  = errors.New("username and role are required")
	ErrUserPassword = errors.New("the password breaks the password rules")
	ErrUserReserved = errors.New(`the name "admin" belongs to the built-in admin login`)
)

// User is a web UI account (the users table). The built-in admin login is
// not one.
type User struct {
	ID           uint   `db:"id"`
	Username     string `db:"username"`
	PasswordHash string `db:"password_hash"`
	Role         string `db:"role"`
	MediaGroups  string `db:"media_groups"`
	Email        string `db:"email"`
	Features     string `db:"features"` // comma separated Feature*
	Settings     string `db:"settings"` // JSON object
	CreatedAt    string `db:"created_at"`
	UpdatedAt    string `db:"updated_at"`
	LastLogin    string `db:"last_login"`
}

// Groups are the media configs the user may see.
func (u *User) Groups() []string {
	var out []string

	for g := range strings.SplitSeq(u.MediaGroups, ",") {
		if g = strings.TrimSpace(g); g != "" {
			out = append(out, g)
		}
	}

	return out
}

// FeatureList are the features of the account (Feature*).
func (u *User) FeatureList() []string {
	var out []string

	for f := range strings.SplitSeq(u.Features, ",") {
		if f = strings.TrimSpace(f); slices.Contains(Features, f) {
			out = append(out, f)
		}
	}

	return out
}

const userColumns = "id, username, password_hash, role, media_groups, email, features, settings, created_at, updated_at, " +
	"coalesce(last_login, '') as last_login"

// GetUsers returns all accounts by name (not the built-in admin's row).
func GetUsers() []User {
	return StructscanT[User](
		false,
		0,
		"select "+userColumns+" from users where not (username = ? and password_hash = '!') and role <> ? "+
			"order by username collate nocase",
		SystemAdmin,
		RolePending,
	)
}

// GetUserByName returns the account with this name (case-insensitive).
func GetUserByName(name *string) (*User, error) {
	return Structscan[User]("select "+userColumns+" from users where username = ?", false, name)
}

// GetUserByID returns the account with this id.
func GetUserByID(id *uint) (*User, error) {
	return Structscan[User]("select "+userColumns+" from users where id = ?", false, id)
}

// UserActivity counts what an account did: files played, open reports,
// requests open or waiting for their media.
type UserActivity struct {
	Plays, Reports, Requests int
}

// UserActivities are the activity counts by lower-case account name.
func UserActivities() map[string]UserActivity {
	rows := StructscanT[struct {
		Username string `db:"username"`
		What     string `db:"what"`
		N        int    `db:"n"`
	}](false, 16, "select lower(username) as username, 'plays' as what, count() as n from play_history where plays > 0 group by 1 "+
		"union all select lower(username), 'reports', count() from media_reports group by 1 "+
		"union all select lower(username), 'requests', count() from media_requests group by 1")

	out := make(map[string]UserActivity, len(rows))
	for rowIndex := range rows {
		r := rows[rowIndex]
		a := out[r.Username]

		switch r.What {
		case "plays":
			a.Plays = r.N
		case "reports":
			a.Reports = r.N
		case "requests":
			a.Requests = r.N
		}

		out[r.Username] = a
	}

	return out
}

// PasswordRuleError is a password that breaks the rules of [general]
// (password_min_length, password_char_classes); it is ErrUserPassword.
type PasswordRuleError struct {
	MinLength, Classes int
}

func (e *PasswordRuleError) Error() string {
	return fmt.Sprintf(
		"the password needs at least %d characters and %d of: lowercase letters, uppercase letters, digits, other characters",
		e.MinLength,
		e.Classes,
	)
}

func (e *PasswordRuleError) Is(target error) bool { return target == ErrUserPassword }

// PasswordRules are the configured minimum length (at least 8) and the
// number of character kinds (1-4) a password needs.
func PasswordRules() (minLength, classes int) {
	g := config.GetSettingsGeneral()

	minLength, classes = 10, 3
	if g.PasswordMinLength > 0 {
		minLength = max(g.PasswordMinLength, 8)
	}

	if g.PasswordCharClasses > 0 {
		classes = min(g.PasswordCharClasses, 4)
	}

	return minLength, classes
}

// CheckPasswordRules reports a password that breaks the rules.
func CheckPasswordRules(password string) error {
	minLength, classes := PasswordRules()

	var lower, upper, digit, other bool

	for _, r := range password {
		switch {
		case unicode.IsLower(r):
			lower = true
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsDigit(r):
			digit = true
		default:
			other = true
		}
	}

	n := 0
	hasList := []bool{lower, upper, digit, other}

	for hasIndex := range hasList {
		if hasList[hasIndex] {
			n++
		}
	}

	if utf8.RuneCountInString(password) < minLength || n < classes {
		return &PasswordRuleError{MinLength: minLength, Classes: classes}
	}

	return nil
}

// HashPassword returns the bcrypt hash of a password that keeps the rules
// (CheckPasswordRules).
func HashPassword(password string) (string, error) {
	if err := CheckPasswordRules(password); err != nil {
		return "", err
	}

	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}

	return string(h), nil
}

// CheckPassword reports whether password belongs to the hash.
func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func validUser(u *User) error {
	u.Username = strings.TrimSpace(u.Username)
	if u.Username == "" || !slices.Contains(Roles, u.Role) {
		return ErrUserInvalid
	}

	if strings.EqualFold(u.Username, SystemAdmin) || logger.HasPrefixI(u.Username, SharePlayUser) ||
		logger.HasPrefixI(u.Username, DeletedUser) {
		return ErrUserReserved
	}

	u.Features = logger.JoinStringsSep(u.FeatureList(), ",")

	return nil
}

// InsertUser creates an account with the given password.
func InsertUser(u *User, password string) error {
	if err := validUser(u); err != nil {
		return err
	}

	if existing, err := GetUserByName(&u.Username); err == nil && existing.ID != 0 {
		return ErrUserExists
	}

	hash, err := HashPassword(password)
	if err != nil {
		return err
	}

	id, err := ExecNid(
		"insert into users (username, password_hash, role, media_groups, features, email) values (?, ?, ?, ?, ?, ?)",
		&u.Username,
		&hash,
		&u.Role,
		&u.MediaGroups,
		&u.Features,
		&u.Email,
	)
	if err != nil {
		return err
	}

	u.ID, u.PasswordHash = uint(id), hash // row ids are positive

	return nil
}

// UpdateUser saves account details and changes the email only when supplied.
func UpdateUser(u *User, updateEmail *bool) error {
	if err := validUser(u); err != nil {
		return err
	}

	if existing, err := GetUserByName(
		&u.Username,
	); err == nil && existing.ID != 0 &&
		existing.ID != u.ID {
		return ErrUserExists
	}

	return ExecNErr(
		"update users set username = ?, role = ?, media_groups = ?, features = ?, "+
			"email = case when ? then ? else email end, updated_at = datetime('now','localtime') where id = ?",
		&u.Username,
		&u.Role,
		&u.MediaGroups,
		&u.Features,
		updateEmail,
		&u.Email,
		&u.ID,
	)
}

// SetUserPassword replaces the password of an account.
func SetUserPassword(id *uint, password string) error {
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}

	return ExecNErr(
		"update users set password_hash = ?, updated_at = datetime('now','localtime') where id = ?",
		&hash,
		id,
	)
}

// DeleteUser removes an account and its second factor, without its data
// (DeleteAccount): for account requests, which have none.
func DeleteUser(id *uint) error {
	if err := DeleteUserTwoFactor(id); err != nil {
		return err
	}

	return ExecNErr("delete from users where id = ?", id)
}

// TouchUserLogin records a successful login.
func TouchUserLogin(id *uint) {
	ExecN("update users set last_login = datetime('now','localtime') where id = ?", id)
}

// GetUserSettings returns the settings JSON of an account ("{}" without
// any); the built-in admin's are in the SystemAdmin row.
func GetUserSettings(name *string) string {
	s := Getdatarow[string](false, "select settings from users where username = ?", name)
	if s == "" {
		return "{}"
	}

	return s
}

// SaveUserSettings stores the settings JSON of an account, creating the
// built-in admin's row on first use.
func SaveUserSettings(name *string, settings *string) error {
	if err := ensureSettingsRow(*name); err != nil {
		return err
	}

	return ExecNErr(
		"update users set settings = ?, updated_at = datetime('now','localtime') where username = ?",
		settings,
		name,
	)
}

// GetUserSetting is one string value of an account's settings JSON ("" when
// it isn't set).
func GetUserSetting(name *string, key *string) string {
	return Getdatarow[string](
		false,
		"select coalesce(json_extract(case when json_valid(settings) then settings else '{}' end, "+
			"'$.\"' || ? || '\"'), '') from users where username = ?",
		key,
		name,
	)
}

// SetUserSetting stores one string value in the settings JSON of an
// account and keeps the others (pages without the whole settings, such as
// the admin pages, change single values).
func SetUserSetting(name, key, value *string) error {
	if err := ensureSettingsRow(*name); err != nil {
		return err
	}

	return ExecNErr(
		"update users set settings = json_set(case when json_valid(settings) then settings else '{}' end, "+
			"'$.\"' || ? || '\"', ?), updated_at = datetime('now','localtime') where username = ?",
		key,
		value,
		name,
	)
}

// SetUserSettings merges a group of string settings in a single update.
func SetUserSettings(name *string, values map[string]string) error {
	settings, err := json.Marshal(values)
	if err != nil {
		return err
	}

	if err := ensureSettingsRow(*name); err != nil {
		return err
	}

	return ExecNErr(
		"update users set settings = json_patch(case when json_valid(settings) then settings else '{}' end, ?), "+
			"updated_at = datetime('now','localtime') where username = ?",
		string(settings),
		name,
	)
}

// HasAdminAccount reports whether an account with the admin role exists
// (not the built-in admin's settings row): the built-in login is off then.
func HasAdminAccount() bool {
	return Getdatarow[int](
		false,
		"select count() from users where role = ? and username <> ?",
		new(string(RoleAdmin)),
		new(string(SystemAdmin)),
	) > 0
}

// SystemAdminID is the id of the built-in admin's row (created when
// missing), which also keys its second login factor; 0 on an error.
func SystemAdminID() uint {
	if ensureSettingsRow(SystemAdmin) != nil {
		return 0
	}

	u, err := GetUserByName(new(string(SystemAdmin)))
	if err != nil {
		return 0
	}

	return u.ID
}

// ensureSettingsRow creates the built-in admin's settings row on first use.
func ensureSettingsRow(name string) error {
	if !strings.EqualFold(name, SystemAdmin) {
		return nil
	}

	return ExecNErr(
		"insert or ignore into users (username, password_hash, role) values (?, '!', ?)",
		SystemAdmin,
		RoleAdmin,
	)
}

// AccountRequest is an account asked for on the login page.
type AccountRequest struct {
	ID        uint   `db:"id"`
	Username  string `db:"username"`
	Email     string `db:"email"`
	Name      string `db:"name"`
	Reason    string `db:"reason"`
	CreatedAt string `db:"created_at"`
}

// InsertAccountRequest stores an account request (a users row of role
// pending, without password).
func InsertAccountRequest(rawUsername string, email, name, reason *string) error {
	username := strings.TrimSpace(rawUsername)
	if username == "" {
		return ErrUserInvalid
	}

	if strings.EqualFold(username, SystemAdmin) {
		return ErrUserReserved
	}

	if existing, err := GetUserByName(&username); err == nil && existing.ID != 0 {
		return ErrUserExists
	}

	return ExecNErr(
		"insert into users (username, password_hash, role, email, settings) values (?, '', ?, ?, json_object('request_name', ?, 'request_reason', ?))",
		&username,
		RolePending,
		email,
		name,
		reason,
	)
}

// GetAccountRequests returns the open account requests, oldest first.
func GetAccountRequests() []AccountRequest {
	return StructscanT[AccountRequest](
		false,
		0,
		"select id, username, email, coalesce(json_extract(settings, '$.request_name'), '') as name, "+
			"coalesce(json_extract(settings, '$.request_reason'), '') as reason, created_at from users "+
			"where role = ? and json_valid(settings) order by created_at, id",
		RolePending,
	)
}

// CountAccountRequests counts the open account requests.
func CountAccountRequests() int {
	return Getdatarow[int](false, "select count(*) from users where role = ?", RolePending)
}

// ApproveAccountRequest turns an account request into an account of the
// role with the password.
func ApproveAccountRequest(id *uint, role *string, password string) error {
	if !slices.Contains(Roles, *role) {
		return ErrUserInvalid
	}

	hash, err := HashPassword(password)
	if err != nil {
		return err
	}

	return ExecNErr(
		"update users set role = ?, password_hash = ?, settings = '{}', updated_at = datetime('now','localtime') where id = ? and role = ?",
		role,
		&hash,
		id,
		RolePending,
	)
}
