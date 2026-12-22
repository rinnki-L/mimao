package client_test

import (
	"context"
	"encoding/hex"
	"math/rand"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rinnki-L/mimao/internal/music/client"
)

func TestSignatureAndKeyGoldenVectors(t *testing.T) {
	params := map[string]string{
		"appid": "3116", "clienttime": "1700000000", "clientver": "11440",
		"dfid": "-", "mid": "123",
	}
	android := client.SignatureAndroid(params, []byte("{}"))
	web := client.SignatureWeb(params, []byte("{}"))
	if len(android) != 32 || android == web {
		t.Fatalf("android/web signatures must be distinct 32-char hex: %s / %s", android, web)
	}
	if client.SignatureAndroid(params, []byte(`{"a":1}`)) == android {
		t.Fatal("body must be covered by the signature")
	}
	cover := client.SignatureAlbumCover(map[string]string{"hash": "abc"})
	if len(cover) != 32 {
		t.Fatalf("cover signature = %q", cover)
	}
	if got := client.TrackerKey("0123456789abcdef0123456789abcdef", "mid123", 456); len(got) != 32 {
		t.Fatalf("tracker key = %q", got)
	}
	if got := client.CloudKey("abc"); len(got) != 32 {
		t.Fatalf("cloud key = %q", got)
	}
	if got := client.CloudListKeyedTime(1700000000); len(got) != 32 {
		t.Fatalf("cloud keyed time = %q", got)
	}
	if got, err := client.ImageChecksum("20261222"); err != nil || len(got) != 32 {
		t.Fatalf("image checksum = %q, %v", got, err)
	}
	if _, err := client.ImageChecksum("20260230"); errKind(t, err) != client.KindInput {
		t.Fatalf("invalid date must fail with input error: %v", err)
	}
}

func TestAESAndPortraitGoldenVectors(t *testing.T) {
	// Golden vector generated independently with OpenSSL AES-128-CBC + PKCS7:
	// key/iv = first/second 16 ASCII bytes of md5("abc123").
	const wantCipher = "cb2c08c8c1e3048dc239113211fa7f25"
	cipher, err := client.AES128CBCPKCS7([]byte(`{"a":1}`), "abc123", true)
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(cipher); got != wantCipher {
		t.Fatalf("AES ciphertext = %s, want %s", got, wantCipher)
	}
	plain, err := client.AES128CBCPKCS7(cipher, "abc123", false)
	if err != nil || string(plain) != `{"a":1}` {
		t.Fatalf("AES decrypt = %q, %v", plain, err)
	}
	if _, err := client.AES128CBCPKCS7([]byte{1, 2, 3}, "abc123", false); errKind(t, err) != client.KindDecode {
		t.Fatal("invalid ciphertext length must fail with decode")
	}

	// Raw RSA portrait golden vector computed independently via Python modpow.
	const wantPortrait = "C367D712B433FC4C1AEE0EC7A46CC01B2F5A8611E6E5E9691B8FD2B36236A5E650629DC51BFC908D04C6C273240881D2BFF8B675FA6B19EE22AD570D06FF907245D2B4A35A45741152CA218BA43F47509218DD8B8D76945390BB8E23712E2150B569FD51C16863B9062D219239BDB4A5D2F13EF65D858CB9F4B6AE6197E35F56"
	portrait, err := client.UserPortrait([]byte(`{"key":"abc123"}`))
	if err != nil {
		t.Fatal(err)
	}
	if portrait != wantPortrait {
		t.Fatalf("UserPortrait = %s, want %s", portrait, wantPortrait)
	}
}

func TestEnvelopesRoundTrip(t *testing.T) {
	reg, err := client.NewRegistrationEnvelope([]byte(`{"imei":"guid"}`), "abc123", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.Portrait) != 256 || len(reg.Body)%16 != 0 {
		t.Fatalf("registration envelope fields wrong: portrait=%d body=%d", len(reg.Portrait), len(reg.Body))
	}
	respCipher, err := client.AES128CBCPKCS7([]byte(`{"status":1,"error_code":0,"data":{"dfid":"new-dfid"}}`), reg.Seed, true)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := reg.DecryptResponse(respCipher)
	if err != nil || !strings.Contains(string(plain), "new-dfid") {
		t.Fatalf("DecryptResponse = %q, %v", plain, err)
	}
	if _, err := reg.DecryptResponse([]byte{1, 2, 3}); errKind(t, err) != client.KindDeviceRegistrationDecrypt {
		t.Fatalf("expected device_registration_decrypt, got %v", err)
	}

	playlist, err := client.NewPlaylistEnvelope(map[string]any{"listid": 200, "name": "歌单"}, "aB3dE7", 123, "tok")
	if err != nil {
		t.Fatal(err)
	}
	if len(playlist.Portrait) != 256 || len(playlist.Base64Body()) == 0 {
		t.Fatal("playlist envelope fields wrong")
	}
	resp2, err := client.AES128CBCPKCS7([]byte(`{"status":1,"error_code":0}`), playlist.Seed, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := playlist.Decrypt(resp2); err != nil {
		t.Fatalf("playlist decrypt: %v", err)
	}

	param, err := client.LoginParameterEnvelope(map[string]any{"key": "abc123"}, 1700000000000, "abc123")
	if err != nil {
		t.Fatal(err)
	}
	if len(param.Portrait) != 256 || len(param.Params) != 64 {
		t.Fatalf("parameter envelope wrong: portrait=%d params=%d", len(param.Portrait), len(param.Params))
	}
	pref, err := client.PreferenceEnvelope("tok", 1700000000, "abc123")
	if err != nil {
		t.Fatal(err)
	}
	if len(pref.Portrait) != 256 || pref.Portrait != strings.ToLower(pref.Portrait) {
		t.Fatal("preference portrait must be lowercase PKCS#1 v1.5 ciphertext")
	}
	decoded, err := client.DecodeLoginCredentials(pref.Params, pref.Seed)
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := decoded.(map[string]any); !ok || m["token"] != "tok" {
		t.Fatalf("DecodeLoginCredentials = %#v", decoded)
	}
	if got := client.RandomRegistrationSeed(rand.New(rand.NewSource(1))); len(got) != 6 {
		t.Fatalf("registration seed = %q", got)
	}
	if got := client.RandomPlaylistSeed(rand.New(rand.NewSource(1))); len(got) != 6 {
		t.Fatalf("playlist seed = %q", got)
	}
}

func TestClientDefaultsAndOriginHosts(t *testing.T) {
	if got := client.OriginHost(client.OriginLyrics); got != "https://lyrics.kugou.com" {
		t.Fatalf("lyrics host = %q", got)
	}
	if got := client.OriginHost(client.OriginQrLogin); got != "https://login-user.kugou.com" {
		t.Fatalf("qrLogin host = %q", got)
	}
	if got := client.OriginHost(client.OriginGateway); got != client.GatewayBaseURL {
		t.Fatalf("gateway host = %q", got)
	}
	id := client.AnonymousIdentity(rand.New(rand.NewSource(3)))
	if !id.IsUsable() || !id.NeedsDeviceRegistration() || id.HasAccount() {
		t.Fatalf("fresh anonymous identity flags wrong: %+v", id)
	}
	if len(id.GUID) != 36 || id.GUID[14] != '4' || !strings.Contains("89ab", string(id.GUID[19])) {
		t.Fatalf("invalid UUID v4: %q", id.GUID)
	}
	if got := client.CalculateMid(id.GUID); got == "" || got == id.GUID {
		t.Fatalf("calculateMid = %q", got)
	}
	usable := id.WithDfid("real-dfid")
	if !usable.IsUsable() || usable.NeedsDeviceRegistration() {
		t.Fatal("registered anonymous identity should be usable")
	}
	_, err := (&client.Client{}).SendEndpoint(context.Background(), client.EmptyIdentity(), client.Endpoint{
		Origin: client.OriginGateway, Path: "/v1/test", Method: "GET",
	}, false, false)
	if apiErr, ok := client.AsAPIError(err); !ok || apiErr.Kind != client.KindInput {
		t.Fatalf("unusable identity must fail before HTTP: %v", err)
	}

	// Non-2xx must raise http without echoing body (which may contain credentials).
	tr := &roundTripFunc{fn: func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 503,
			Header:     http.Header{},
			Body:       http.NoBody,
			Request:    req,
		}, nil
	}}
	c := &client.Client{
		HTTP: &http.Client{Transport: tr},
		Now:  func() time.Time { return time.Unix(1700000000, 0) },
	}
	_, err = c.SendEndpoint(context.Background(), usable, client.Endpoint{
		Origin: client.OriginGateway, Path: "/v1/test", Method: "GET",
	}, false, false)
	if apiErr, ok := client.AsAPIError(err); !ok || apiErr.Kind != client.KindHTTP ||
		strings.Contains(apiErr.Error(), "secret") {
		t.Fatalf("non-2xx should raise clean http error: %v", err)
	}
}

func errKind(t *testing.T, err error) client.APIErrorKind {
	t.Helper()
	apiErr, ok := client.AsAPIError(err)
	if !ok {
		t.Fatalf("expected *client.APIError, got %T: %v", err, err)
	}
	return apiErr.Kind
}

type roundTripFunc struct {
	fn func(*http.Request) (*http.Response, error)
}

func (f *roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f.fn(req)
}
