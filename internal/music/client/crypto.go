package client

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	mathrand "math/rand"
	"sort"
	"strings"
	"time"
)

// Lite protocol public key (crypto.rs LITE_PUBLIC_KEY), 1024-bit RSA, e=65537.
const liteModulusHex = "00c40a2d0da76511f3bb1cc2bbd3afbd8bea83b4d6b05b6c13eb8920c53f1af7679b32ba0d" +
	"0edb843240ef1b836efed3ee240734c14c1399fd6594d16af22f52525d14d72e0155c6dcc8" +
	"638d4f7bb94f3a0b1f4c29f991972f2a160a25eb0a9e724336be7f69bbd319ffab1c6dd847" +
	"0b021dc434f3faba89f4a2a01b33bdbdd08b"

var (
	liteModulus, _ = new(big.Int).SetString(liteModulusHex, 16)
	liteExponent   = 65537
	litePublicKey  = &rsa.PublicKey{N: liteModulus, E: liteExponent}
)

// NewSecureMathRand returns a math/rand source seeded from crypto/rand.
func NewSecureMathRand() *mathrand.Rand {
	var seed [32]byte
	if _, err := io.ReadFull(rand.Reader, seed[:]); err != nil {
		panic("client: crypto/rand unavailable: " + err.Error())
	}
	return mathrand.New(mathrand.NewSource(int64(new(big.Int).SetBytes(seed[:]).Uint64())))
}

func newSecureSource() *mathrand.Rand { return NewSecureMathRand() }

// AES128CBCPKCS7 encrypts or decrypts with key/iv = first/second 16 ASCII bytes
// of md5(seed) hex (registration and playlist envelopes).
func AES128CBCPKCS7(input []byte, seed string, encrypt bool) ([]byte, error) {
	keyMaterial := []byte(md5HexString(seed))
	return aesCBCPKCS7(input, keyMaterial[:16], keyMaterial[16:32], encrypt)
}

// AES256CBCPKCS7 encrypts or decrypts with an explicit 32-byte key and 16-byte iv.
func AES256CBCPKCS7(input, key, iv []byte, encrypt bool) ([]byte, error) {
	return aesCBCPKCS7(input, key, iv, encrypt)
}

func aesCBCPKCS7(input, key, iv []byte, encrypt bool) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, NewAPIError(KindEncoding, "加密算法初始化失败")
	}
	if encrypt {
		padLen := aes.BlockSize - len(input)%aes.BlockSize
		pad := bytesRepeat(byte(padLen), padLen)
		plain := append(append([]byte(nil), input...), pad...)
		out := make([]byte, len(plain))
		cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, plain)
		return out, nil
	}
	if len(input) == 0 || len(input)%aes.BlockSize != 0 {
		return nil, NewAPIError(KindDecode, "密文长度不是块大小的整数倍")
	}
	out := make([]byte, len(input))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, input)
	padLen := int(out[len(out)-1])
	if padLen == 0 || padLen > aes.BlockSize || padLen > len(out) {
		return nil, NewAPIError(KindDecode, "密文填充无效")
	}
	for _, b := range out[len(out)-padLen:] {
		if int(b) != padLen {
			return nil, NewAPIError(KindDecode, "密文填充无效")
		}
	}
	return out[:len(out)-padLen], nil
}

func bytesRepeat(b byte, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return out
}

// RSAPKCS1v15EncryptBase64 encrypts using PKCS#1 v1.5 and returns base64.
func RSAPKCS1v15EncryptBase64(plain []byte, r io.Reader) (string, error) {
	if r == nil {
		r = rand.Reader
	}
	ciphertext, err := rsa.EncryptPKCS1v15(r, litePublicKey, plain)
	if err != nil {
		return "", NewAPIError(KindEncoding, "RSA 加密失败")
	}
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// RSAPKCS1v15EncryptHex encrypts using PKCS#1 v1.5 and returns uppercase hex.
func RSAPKCS1v15EncryptHex(plain []byte, r io.Reader, upper bool) (string, error) {
	if r == nil {
		r = rand.Reader
	}
	ciphertext, err := rsa.EncryptPKCS1v15(r, litePublicKey, plain)
	if err != nil {
		return "", NewAPIError(KindEncoding, "RSA 加密失败")
	}
	encoded := hex.EncodeToString(ciphertext)
	if upper {
		return strings.ToUpper(encoded), nil
	}
	return encoded, nil
}

// UserPortrait performs raw RSA (right zero-padded, not PKCS#1/OAEP) and
// returns uppercase hex, matching crypto.rs user_portrait.
func UserPortrait(plain []byte) (string, error) {
	const keySize = 128
	if len(plain) > keySize {
		return "", NewAPIError(KindInput, "账号凭证长度超出协议限制")
	}
	padded := make([]byte, keySize)
	copy(padded, plain)
	base := new(big.Int).SetBytes(padded)
	c := new(big.Int).Exp(base, big.NewInt(int64(liteExponent)), liteModulus)
	return strings.ToUpper(hex.EncodeToString(leftPadBytes(c.Bytes(), keySize))), nil
}

func leftPadBytes(src []byte, size int) []byte {
	if len(src) >= size {
		return src[len(src)-size:]
	}
	out := make([]byte, size)
	copy(out[size-len(src):], src)
	return out
}

// RegistrationEnvelope carries the encrypted device registration payload.
type RegistrationEnvelope struct {
	Seed     string
	Body     []byte
	Portrait string
}

// RandomRegistrationSeed returns a 6-character lowercase alphanumeric seed,
// with the upstream modulo-bias rejection (>=252).
func RandomRegistrationSeed(r *mathrand.Rand) string {
	if r == nil {
		r = NewSecureMathRand()
	}
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	var b strings.Builder
	for b.Len() < 6 {
		entropy := r.Intn(256)
		if entropy < 252 {
			b.WriteByte(alphabet[entropy%len(alphabet)])
		}
	}
	return b.String()
}

// NewRegistrationEnvelope encrypts pre-ordered JSON (field order preserved),
// with portrait = RSA-PKCS1v15({"aes":seed,"uid":uid,"token":token}) uppercase hex.
func NewRegistrationEnvelope(plainJSON []byte, seed string, userID int, token string) (*RegistrationEnvelope, error) {
	body, err := AES128CBCPKCS7(plainJSON, seed, true)
	if err != nil {
		return nil, err
	}
	portraitJSON := fmt.Sprintf(`{"aes":%q,"uid":%d,"token":%q}`, seed, userID, token)
	portrait, err := RSAPKCS1v15EncryptHex([]byte(portraitJSON), nil, true)
	if err != nil {
		return nil, err
	}
	return &RegistrationEnvelope{Seed: seed, Body: body, Portrait: portrait}, nil
}

// Base64Body returns the ASCII bytes of base64(body) sent as the POST body.
func (e *RegistrationEnvelope) Base64Body() []byte {
	return []byte(base64.StdEncoding.EncodeToString(e.Body))
}

// DecryptResponse decrypts the binary response using the envelope's own seed.
func (e *RegistrationEnvelope) DecryptResponse(ciphertext []byte) ([]byte, error) {
	plain, err := AES128CBCPKCS7(ciphertext, e.Seed, false)
	if err != nil {
		return nil, NewAPIError(KindDeviceRegistrationDecrypt, "无法解密设备服务返回的数据")
	}
	return plain, nil
}

// PlaylistEnvelope is the AES-128 + RSA envelope used by cloud playlist writes.
type PlaylistEnvelope struct {
	Seed     string
	Portrait string
	Body     []byte
}

// RandomPlaylistSeed returns a 6-character seed from the 62-char alphabet.
func RandomPlaylistSeed(r *mathrand.Rand) string {
	if r == nil {
		r = NewSecureMathRand()
	}
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	var b strings.Builder
	for b.Len() < 6 {
		entropy := r.Intn(256)
		if entropy < 248 {
			b.WriteByte(alphabet[entropy%len(alphabet)])
		}
	}
	return b.String()
}

// NewPlaylistEnvelope builds an envelope from a value serialized with sorted
// JSON keys (BTreeMap order).
func NewPlaylistEnvelope(value any, seed string, userID int, token string) (*PlaylistEnvelope, error) {
	plain, err := SortedJSON(value)
	if err != nil {
		return nil, err
	}
	body, err := AES128CBCPKCS7(plain, seed, true)
	if err != nil {
		return nil, err
	}
	portraitJSON := fmt.Sprintf(`{"aes":%q,"uid":%d,"token":%q}`, seed, userID, token)
	portrait, err := RSAPKCS1v15EncryptHex([]byte(portraitJSON), nil, false)
	if err != nil {
		return nil, err
	}
	return &PlaylistEnvelope{Seed: seed, Portrait: portrait, Body: body}, nil
}

// Base64Body returns base64(body) as ASCII bytes (used by playlist_del).
func (e *PlaylistEnvelope) Base64Body() []byte {
	return []byte(base64.StdEncoding.EncodeToString(e.Body))
}

// Decrypt decrypts the binary response using the envelope's own seed.
func (e *PlaylistEnvelope) Decrypt(ciphertext []byte) ([]byte, error) {
	plain, err := AES128CBCPKCS7(ciphertext, e.Seed, false)
	if err != nil {
		return nil, NewAPIError(KindDecode, "无法解密歌单服务返回的数据")
	}
	return plain, nil
}

// ParameterEnvelope is the login/verification/preference parameter envelope.
type ParameterEnvelope struct {
	Portrait string
	Params   string // lowercase hex AES-256-CBC ciphertext
	Seed     string
}

// LoginParameterEnvelope encrypts value with sorted JSON keys and builds a raw
// RSA portrait containing clienttime_ms and key (uppercase hex).
func LoginParameterEnvelope(value any, timestampMs int64, seed string) (*ParameterEnvelope, error) {
	return parameterEnvelope(value, seed, &timestampMs, false)
}

// VerificationEnvelope builds a portrait without timestamp (lowercase hex).
func VerificationEnvelope(value any, seed string) (*ParameterEnvelope, error) {
	return parameterEnvelope(value, seed, nil, false)
}

// LoginEnvelope builds a timestamped login envelope (uppercase hex portrait).
func LoginEnvelope(value any, timestampMs int64, seed string) (*ParameterEnvelope, error) {
	return parameterEnvelope(value, seed, &timestampMs, true)
}

// PreferenceEnvelope encrypts only the token and uses PKCS#1 v1.5 for the
// portrait (upstream: must not reuse login's raw-RSA variant).
func PreferenceEnvelope(token string, seconds int64, seed string) (*ParameterEnvelope, error) {
	keyMaterial := []byte(md5HexString(seed))
	paramsPlain, err := SortedJSON(map[string]any{"token": token})
	if err != nil {
		return nil, err
	}
	params, err := AES256CBCPKCS7(paramsPlain, keyMaterial, keyMaterial[16:32], true)
	if err != nil {
		return nil, err
	}
	publicPlain, err := SortedJSON(map[string]any{
		"clienttime": fmt.Sprint(seconds),
		"key":        seed,
	})
	if err != nil {
		return nil, err
	}
	portrait, err := RSAPKCS1v15EncryptHex(publicPlain, nil, false)
	if err != nil {
		return nil, err
	}
	return &ParameterEnvelope{
		Portrait: portrait,
		Params:   hex.EncodeToString(params),
		Seed:     seed,
	}, nil
}

func parameterEnvelope(value any, seed string, timestampMs *int64, upperPortrait bool) (*ParameterEnvelope, error) {
	if seed == "" {
		seed = randomHexSeed(8, nil)
	}
	keyMaterial := []byte(md5HexString(seed))
	plain, err := SortedJSON(value)
	if err != nil {
		return nil, err
	}
	params, err := AES256CBCPKCS7(plain, keyMaterial, keyMaterial[16:32], true)
	if err != nil {
		return nil, err
	}
	public := map[string]any{"key": seed}
	if timestampMs != nil {
		public["clienttime_ms"] = *timestampMs
	}
	publicPlain, err := SortedJSON(public)
	if err != nil {
		return nil, err
	}
	portrait, err := UserPortrait(publicPlain)
	if err != nil {
		return nil, err
	}
	if !upperPortrait {
		portrait = strings.ToLower(portrait)
	}
	return &ParameterEnvelope{
		Portrait: portrait,
		Params:   hex.EncodeToString(params),
		Seed:     seed,
	}, nil
}

// DecodeLoginCredentials decrypts a hex AES-256-CBC credential and returns
// either a JSON object (map[string]any) or a raw token string.
func DecodeLoginCredentials(ciphertextHex, seed string) (any, error) {
	ct, err := unhex(ciphertextHex)
	if err != nil {
		return nil, NewAPIError(KindDecode, "密文不是合法 hex")
	}
	keyMaterial := []byte(md5HexString(seed))
	plain, err := AES256CBCPKCS7(ct, keyMaterial, keyMaterial[16:32], false)
	if err != nil {
		return nil, NewAPIError(KindDecode, "无法解密登录凭证")
	}
	var obj map[string]any
	if err := json.Unmarshal(plain, &obj); err == nil {
		return obj, nil
	}
	text := string(plain)
	if text != "" {
		return text, nil
	}
	return nil, NewAPIError(KindDecode, "登录凭证结构无效")
}

func unhex(s string) ([]byte, error) {
	if len(s) == 0 || len(s)%2 != 0 {
		return nil, fmt.Errorf("invalid hex length")
	}
	return hex.DecodeString(s)
}

func randomHexSeed(byteCount int, r *mathrand.Rand) string {
	if r == nil {
		r = NewSecureMathRand()
	}
	b := make([]byte, byteCount)
	for i := range b {
		b[i] = byte(r.Intn(256))
	}
	return hex.EncodeToString(b)
}

// CloudListKeyedTime is the cloudlist keyed_time hash (cloudlist.rs).
func CloudListKeyedTime(seconds int64) string {
	return md5HexString(fmt.Sprintf("3116LnT6xpN3khm36zse0QzvmgTZ3waWdRSA11440%d", seconds))
}

// ImageChecksum validates a yyyyMMdd date and returns the upload checksum.
func ImageChecksum(date string) (string, error) {
	if len(date) != 8 {
		return "", NewAPIError(KindInput, "图片上传日期无效")
	}
	for i := 0; i < 8; i++ {
		if date[i] < '0' || date[i] > '9' {
			return "", NewAPIError(KindInput, "图片上传日期无效")
		}
	}
	year := int(date[0]-'0')*1000 + int(date[1]-'0')*100 + int(date[2]-'0')*10 + int(date[3]-'0')
	month := int(date[4]-'0')*10 + int(date[5]-'0')
	day := int(date[6]-'0')*10 + int(date[7]-'0')
	leap := year%4 == 0 && (year%100 != 0 || year%400 == 0)
	days := [12]int{31, 29, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30}
	if month < 1 || month > 12 {
		return "", NewAPIError(KindInput, "图片上传日期无效")
	}
	maxDay := days[month-1]
	if month == 2 && !leap {
		maxDay = 28
	}
	if year == 0 || day == 0 || day > maxDay {
		return "", NewAPIError(KindInput, "图片上传日期无效")
	}
	return md5HexString(date + "hewry678WEK23D"), nil
}

// SortedJSON encodes value with recursively sorted map keys (serde_json BTreeMap).
func SortedJSON(value any) ([]byte, error) {
	normalized := sortJSONValue(value)
	return json.Marshal(normalized)
}

func sortJSONValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make(map[string]any, len(v))
		for _, k := range keys {
			out[k] = sortJSONValue(v[k])
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = sortJSONValue(item)
		}
		return out
	case []string:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = item
		}
		return out
	default:
		return value
	}
}

// UnixSeconds returns seconds from an injected clock or wall clock.
func UnixSeconds(now func() time.Time) int64 {
	if now == nil {
		now = time.Now
	}
	return now().Unix()
}
