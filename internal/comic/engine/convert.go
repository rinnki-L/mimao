package engine

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// convert handles `method: 'convert'` from Venera's Convert.* API. The return
// value is a Go value converted to native JS by Bridge.toJS (byte slices become
// JS arrays of numbers, matching Dart's List<int> semantics).
func convert(msg map[string]any) (any, error) {
	typ := asString(msg["type"])
	encode := msg["isEncode"] != false
	raw := msg["value"]

	switch typ {
	case "utf8":
		if encode {
			return []byte(asString(raw)), nil
		}
		return string(toBytes(raw)), nil
	case "gbk":
		// GBK codec via x/text; decode returns a UTF-8 string (Venera semantics).
		if encode {
			out, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(asString(raw)))
			if err != nil {
				return []byte(asString(raw)), nil
			}
			return out, nil
		}
		out, err := simplifiedchinese.GBK.NewDecoder().Bytes(toBytes(raw))
		if err != nil {
			return string(toBytes(raw)), nil
		}
		return string(out), nil
	case "base64":
		if encode {
			return base64.StdEncoding.EncodeToString(toBytes(raw)), nil
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(asString(raw)))
		if err != nil {
			return nil, fmt.Errorf("Convert.decodeBase64: %w", err)
		}
		return decoded, nil
	case "md5":
		sum := md5.Sum(toBytes(raw))
		return sum[:], nil
	case "sha1":
		sum := sha1.Sum(toBytes(raw))
		return sum[:], nil
	case "sha256":
		sum := sha256.Sum256(toBytes(raw))
		return sum[:], nil
	case "sha512":
		sum := sha512.Sum512(toBytes(raw))
		return sum[:], nil
	case "hmac":
		key := toBytes(msg["key"])
		value := toBytes(msg["value"])
		var mac interface {
			Write([]byte) (int, error)
			Sum([]byte) []byte
		}
		switch asString(msg["hash"]) {
		case "sha1":
			mac = hmac.New(sha1.New, key)
		case "sha256":
			mac = hmac.New(sha256.New, key)
		case "sha512":
			mac = hmac.New(sha512.New, key)
		default:
			mac = hmac.New(md5.New, key)
		}
		_, _ = mac.Write(value)
		digest := mac.Sum(nil)
		if msg["isString"] == true {
			return hex.EncodeToString(digest), nil
		}
		return digest, nil
	case "aes-ecb", "aes-cbc":
		return aesBlocks(msg, typ == "aes-ecb", encode)
	default:
		return nil, fmt.Errorf("Convert: 不支持的操作 %q", typ)
	}
}

// aesBlocks mirrors Venera's raw AES primitive: no automatic padding, input
// length must be a multiple of 16 and key length 16/24/32.
func aesBlocks(msg map[string]any, ecb, encode bool) (any, error) {
	key := toBytes(msg["key"])
	if len(key) != 16 && len(key) != 24 && len(key) != 32 {
		return nil, fmt.Errorf("Convert AES: 非法密钥长度 %d", len(key))
	}
	input := toBytes(msg["value"])
	if len(input) == 0 || len(input)%aes.BlockSize != 0 {
		return nil, fmt.Errorf("Convert AES: 输入必须是 16 字节的整数倍")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(input))
	if ecb {
		for off := 0; off < len(input); off += aes.BlockSize {
			if encode {
				block.Encrypt(out[off:off+aes.BlockSize], input[off:off+aes.BlockSize])
			} else {
				block.Decrypt(out[off:off+aes.BlockSize], input[off:off+aes.BlockSize])
			}
		}
		return out, nil
	}
	iv := toBytes(msg["iv"])
	if len(iv) != aes.BlockSize {
		return nil, fmt.Errorf("Convert AES-CBC: 非法 IV 长度 %d", len(iv))
	}
	if encode {
		cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, input)
	} else {
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, input)
	}
	return out, nil
}

func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func randomValue(msg map[string]any) any {
	min := asFloat(msg["min"])
	max := asFloat(msg["max"])
	if asString(msg["type"]) == "double" {
		n, err := rand.Int(rand.Reader, big.NewInt(1<<53))
		if err != nil {
			return min
		}
		return min + float64(n.Int64())/(1<<53)*(max-min)
	}
	if max <= min {
		return int64(min)
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(max-min)))
	if err != nil {
		return int64(min)
	}
	return int64(min) + n.Int64()
}

// toBytes accepts JS arrays (decoded as []any), strings, Go byte slices and
// typed values coming back from goja's Export().
func toBytes(v any) []byte {
	switch x := v.(type) {
	case nil:
		return nil
	case []byte:
		return x
	case string:
		return []byte(x)
	case []any:
		out := make([]byte, 0, len(x))
		for _, item := range x {
			out = append(out, byte(asFloat(item)))
		}
		return out
	case []int:
		out := make([]byte, len(x))
		for i, n := range x {
			out[i] = byte(n)
		}
		return out
	default:
		return []byte(fmt.Sprint(v))
	}
}
