package client

import (
	"crypto/md5"
	"encoding/hex"
	"sort"
	"strconv"
)

// Signature salts from EchoMusicNext util/signature.rs.
const (
	saltAndroid    = "LnT6xpN3khm36zse0QzvmgTZ3waWdRSA"
	saltWeb        = "NVPh5oo715z5DIWAeQlhMDsWXXQV4hwt"
	saltAlbumCover = "OIlwieks28dk2k092lksi2UIkp"
	trackerSalt    = "185672dd44712f60bb1736df5a377e823116"
	cloudSalt      = "20026ebd1ac3134c880bda6a2194537843caa0162e2e7"
)

// SignatureAndroid computes the MD5 signature for Android gateway endpoints:
// salt + sorted "key=value" concatenation + body + salt.
// params must contain raw (unencoded) values, excluding "signature" itself.
func SignatureAndroid(params map[string]string, body []byte) string {
	return md5Signature([]byte(saltAndroid), params, body)
}

// SignatureWeb is used by QR login / device logout / sum comment origins.
func SignatureWeb(params map[string]string, body []byte) string {
	return md5Signature([]byte(saltWeb), params, body)
}

// SignatureAlbumCover signs standard/mobile CDN cover requests.
func SignatureAlbumCover(params map[string]string) string {
	return md5Signature([]byte(saltAlbumCover), params, nil)
}

// TrackerKey computes the private tracker key for the exact hash/mid/userID.
func TrackerKey(hash, mid string, userID int) string {
	return md5Hex([]byte(hash + trackerSalt + mid + strconv.Itoa(userID)))
}

// CloudKey computes the cloud playlist key.
func CloudKey(hash string) string {
	return md5Hex([]byte("musicclound" + hash + cloudSalt))
}

func md5Signature(salt []byte, params map[string]string, body []byte) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := md5.New()
	_, _ = h.Write(salt)
	for _, k := range keys {
		_, _ = h.Write([]byte(k))
		_, _ = h.Write([]byte{'='})
		_, _ = h.Write([]byte(params[k]))
	}
	_, _ = h.Write(body)
	_, _ = h.Write(salt)
	return hex.EncodeToString(h.Sum(nil))
}

func md5Hex(b []byte) string {
	sum := md5.Sum(b)
	return hex.EncodeToString(sum[:])
}

func md5HexString(s string) string { return md5Hex([]byte(s)) }
