package client

import (
	"crypto/md5"
	"encoding/json"
	"fmt"
	"math/big"
	"math/rand"
	"os"
	"path/filepath"
)

// Identity is the device/account snapshot passed explicitly to every endpoint.
// It is the Go counterpart of KugouIdentity (client/kugou_identity.dart).
type Identity struct {
	UserID            int    `json:"userId"`
	Token             string `json:"token"`
	T1                string `json:"t1"`
	Mid               string `json:"mid"`
	Dfid              string `json:"dfid"`
	UUID              string `json:"uuid"`
	GUID              string `json:"guid"`
	Mac               string `json:"mac"`
	DeviceName        string `json:"deviceName"`
	RenderFingerprint string `json:"renderFingerprint"`
	Nickname          string `json:"nickname"`
	AvatarURL         string `json:"avatarUrl"`
}

// EmptyIdentity represents "no identity bootstrapped yet" (guid empty).
func EmptyIdentity() Identity { return Identity{} }

// AnonymousIdentity creates a fresh anonymous device: guid = UUID v4,
// mid = decimal(MD5(guid)), dfid = '-' (upgraded by register_dev), uuid/mac
// follow the upstream constants.
func AnonymousIdentity(r *rand.Rand) Identity {
	guid := NewGUID(r)
	return Identity{
		Mid:  CalculateMid(guid),
		Dfid: "-",
		UUID: "-",
		GUID: guid,
		Mac:  "02:00:00:00:00:00",
	}
}

// HasAccount reports whether an account token is attached.
func (i Identity) HasAccount() bool { return i.UserID != 0 && i.Token != "" }

// AccountLabel is the settings title: nickname when present, else "用户 <id>".
func (i Identity) AccountLabel() string {
	if i.Nickname != "" {
		return i.Nickname
	}
	return fmt.Sprintf("用户 %d", i.UserID)
}

// IsUsable is the gateway precondition (mid/dfid present, account fields
// consistent, no stale t1 on an anonymous identity).
func (i Identity) IsUsable() bool {
	return i.Mid != "" && i.Dfid != "" &&
		(i.UserID == 0) == (i.Token == "") &&
		!(i.UserID == 0 && i.T1 != "")
}

// NeedsDeviceRegistration reports whether dfid is still the '-' placeholder.
func (i Identity) NeedsDeviceRegistration() bool {
	return i.Dfid == "" || i.Dfid == "-"
}

func (i Identity) WithDfid(dfid string) Identity {
	i.Dfid = dfid
	return i
}

// WithAccount merges account fields, keeping device fields untouched.
func (i Identity) WithAccount(userID int, token, t1, nickname, avatarURL string) Identity {
	i.UserID = userID
	i.Token = token
	i.T1 = t1
	i.Nickname = nickname
	i.AvatarURL = avatarURL
	return i
}

// WithoutAccount strips account fields for registration and QR login.
func (i Identity) WithoutAccount() Identity {
	i.UserID = 0
	i.Token = ""
	i.T1 = ""
	i.Nickname = ""
	i.AvatarURL = ""
	return i
}

// IdentityNotUsableError reports only presence flags, never credential values.
func IdentityNotUsableError(i Identity) *APIError {
	return NewAPIError(KindInput, fmt.Sprintf(
		"账号或设备上下文不完整（mid=%s/dfid=%s/账号=%s）",
		presence(i.Mid != ""), presence(i.Dfid != ""), presence(i.HasAccount()),
	))
}

func presence(ok bool) string {
	if ok {
		return "有"
	}
	return "缺"
}

// NewGUID returns a UUID v4 string (8-4-4-4-12, version 4, variant 8/9/a/b).
// When r is nil, crypto/rand-backed math/rand is used.
func NewGUID(r *rand.Rand) string {
	if r == nil {
		r = rand.New(newSecureSource())
	}
	const hexDigits = "0123456789abcdef"
	buf := make([]byte, 36)
	write := func(pos, count int) {
		for k := 0; k < count; k++ {
			buf[pos+k] = hexDigits[r.Intn(16)]
		}
	}
	write(0, 8)
	buf[8] = '-'
	write(9, 4)
	buf[13] = '-'
	buf[14] = '4'
	write(15, 3)
	buf[18] = '-'
	buf[19] = "89ab"[r.Intn(4)]
	write(20, 3)
	buf[23] = '-'
	write(24, 12)
	return string(buf)
}

// CalculateMid implements calculateMid: MD5 hex interpreted as a big-endian
// hexadecimal integer, rendered in decimal.
func CalculateMid(input string) string {
	sum := md5.Sum([]byte(input))
	n := new(big.Int).SetBytes(sum[:])
	return n.String()
}

// IdentityStore persists the identity snapshot as a single JSON file
// (<directory>/music_identity.json). Corrupt files are treated as absent.
type IdentityStore struct {
	Directory string
}

func (s IdentityStore) path() string {
	return filepath.Join(s.Directory, "music_identity.json")
}

// Load returns nil when the file is missing or corrupt.
func (s IdentityStore) Load() (*Identity, error) {
	data, err := os.ReadFile(s.path())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var id Identity
	if err := json.Unmarshal(data, &id); err != nil {
		return nil, nil
	}
	return &id, nil
}

// Save writes the identity snapshot with 0600 permissions (contains token).
func (s IdentityStore) Save(id Identity) error {
	if err := os.MkdirAll(s.Directory, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(id, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(s.path(), data, 0o600)
}

// Delete removes the identity file, reporting whether it existed.
func (s IdentityStore) Delete() (bool, error) {
	err := os.Remove(s.path())
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}
