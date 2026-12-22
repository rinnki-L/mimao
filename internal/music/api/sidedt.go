package api

import (
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/big"
	mathrand "math/rand"
	"strconv"
	"strings"
	"time"

	"github.com/rinnki-L/mimao/internal/music/client"
)

const verificationModulusHex = "a16dbe625a3c00b78f4904cfd31045945984387bc10fdb52facec30657ca12ed" +
	"d1cf3bd94da5f526d61b5f8f80554aa3e80473f0833e08a072a8616f6c737f5b" +
	"ae17c4d23eabbcf7e9a8c22f75532765b91bd302262b5cea819b8ab7b83507e1" +
	"684ab49c2fa1c41590bc26c815f940d88b6b2d46d253bcf56c703f6be8e5426e" +
	"0e5af63e20a9d3af23894cfb93d7234e5636c9f3004b2b2d83810afda4fa963e" +
	"6110b46a51e4833d57c29aa3a3da49d29839619b5f78b6f91cc82a1bd9531c6d" +
	"2707556ea3e50cf956f61e3fc4805ce7a2e0bebe1a225f2716dc1b8f85095544" +
	"c5b86aecd2d63d1ffb57bd9db675408ab86c56fe05bb645fa05f3eaf1ed61aad"

var (
	verificationModulus, _ = new(big.Int).SetString(verificationModulusHex, 16)
	verificationPublicKey  = &rsa.PublicKey{N: verificationModulus, E: 65537}
	sidedtAESIV            = []byte("kugousecurity123")
)

// SidedtFingerprint is the local simulated human-interaction fingerprint
// (generate_simulate.rs Fingerprint). SID/EDT are never logged.
type SidedtFingerprint struct {
	SID string
	EDT string
}

// GenerateSidedtFingerprint implements generate_simulate.rs::generate:
// trajectory events → AES-128-CBC with md5(16 random bytes) hex prefix as key,
// fixed IV "kugousecurity123", and SID = RSA-OAEP-SHA256(key).
func GenerateSidedtFingerprint(id client.Identity, r *mathrand.Rand, now func() time.Time) (SidedtFingerprint, error) {
	if r == nil {
		r = client.NewSecureMathRand()
	}
	if now == nil {
		now = time.Now
	}
	between := func(min, max int) int { return min + r.Intn(max-min+1) }
	jitter := func(scale float64) float64 {
		return (float64(r.Intn(4294967296))/4294967295.0 - 0.5) * scale
	}
	const sentinel = 4294967295
	s := sentinel - between(0, 19)
	sentinelStr := strconv.Itoa(s)
	events := []string{"5,0,0:5," + sentinelStr + ",0:5,0,0:5," + sentinelStr + ",0"}
	elapsed := between(5, 20)
	index := 0
	events = append(events, fmt.Sprintf("6,%d,%d,750,500:6,%s,%d,750,500", elapsed, index, sentinelStr, index))
	index++
	for round := 0; round < 3; round++ {
		elapsed += between(80, 600)
		events = append(events, fmt.Sprintf("5,%d,%d:5,%s,%d", elapsed, index, sentinelStr, index))
		index++
	}
	points := between(30, 60)
	sx, sy := float64(between(200, 600)), float64(between(200, 500))
	ex, ey := float64(between(500, 700)), float64(between(80, 150))
	c1x := sx + (ex-sx)*0.3 + jitter(160.0)
	c1y := sy + (ey-sy)*0.2 + jitter(120.0)
	c2x := sx + (ex-sx)*0.7 + jitter(120.0)
	c2y := sy + (ey-sy)*0.8 + jitter(80.0)
	for i := 0; i <= points; i++ {
		t := float64(i) / float64(points)
		u := 1.0 - t
		scale := max(3.0-t*2.5, 0.5)
		x := int(u*u*u*sx + 3*u*u*t*c1x + 3*u*t*t*c2x + t*t*t*ex + jitter(scale))
		y := int(u*u*u*sy + 3*u*u*t*c1y + 3*u*t*t*c2y + t*t*t*ey + jitter(scale))
		elapsed += between(8, 50)
		subIndex := i % 2
		events = append(events, fmt.Sprintf("3,%d,%d,%d,%d:3,%s,%d,%d,%d",
			elapsed, subIndex, x, y, sentinelStr, subIndex, x, y))
		if i > 0 && i%12 == 0 {
			elapsed += between(20, 60)
			events = append(events, fmt.Sprintf("5,%d,%d:5,%s,%d", elapsed, index, sentinelStr, index))
			index++
		}
	}
	elapsed += between(5, 30)
	events = append(events, fmt.Sprintf("3,%d,1,%d,%d:3,%s,1,%d,%d",
		elapsed, int(float64(ex)+jitter(10.0)), int(float64(ey)+jitter(10.0)),
		sentinelStr, int(ex), int(ey)))

	fingerprint := id.RenderFingerprint
	if fingerprint == "" {
		fingerprint = strconv.FormatUint(uint64(r.Int63())<<1|uint64(r.Intn(2)), 10)
	}
	plain := fmt.Sprintf("mid=%s;userid=%d;dfid=%s;webgl=%s;webdriver=0;ts=%d;data=%s",
		id.Mid, id.UserID, id.Dfid, fingerprint, now().UnixMilli(), strings.Join(events, ":"))
	entropy := make([]byte, 16)
	for i := range entropy {
		entropy[i] = byte(r.Intn(256))
	}
	digestSum := md5.Sum(entropy)
	key := []byte(hex.EncodeToString(digestSum[:])[:16])
	ciphertext, err := client.AES256CBCPKCS7([]byte(plain), key, sidedtAESIV, true)
	if err != nil {
		return SidedtFingerprint{}, err
	}
	sid, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, verificationPublicKey, key, nil)
	if err != nil {
		return SidedtFingerprint{}, client.NewAPIError(client.KindEncoding, "指纹加密失败")
	}
	return SidedtFingerprint{
		SID: base64.StdEncoding.EncodeToString(sid),
		EDT: base64.StdEncoding.EncodeToString(ciphertext),
	}, nil
}
