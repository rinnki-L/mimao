package backup

import (
	"context"
	"time"

	"github.com/rinnki-L/mimao/internal/novel/data"
)

// Service bundles the pieces the novel UI (or any caller) needs to run a real
// backup/restore: a WebDAV transport, optional payload encryption, and the
// apply/undo execution layer. The UI is wired to this in a later batch; nothing
// here touches the UI package.
type Service struct {
	// Client performs the network PUT/GET against a WebDAV endpoint. A
	// *HTTPClient (real) or *MemoryClient (tests/preview) can be plugged in.
	Client WebDAVClient
}

// NewService builds a Service around client. Pass nil to run without network.
func NewService(client WebDAVClient) *Service {
	return &Service{Client: client}
}

// Encrypt seals plaintext backup bytes with password.
func (s *Service) Encrypt(plain []byte, password string) ([]byte, error) {
	return Encrypt(plain, password)
}

// Decrypt opens an encrypted backup package.
func (s *Service) Decrypt(blob []byte, password string) ([]byte, error) {
	return Decrypt(blob, password)
}

// EncryptDocument encodes + seals a document.
func (s *Service) EncryptDocument(doc Document, password string) ([]byte, error) {
	return EncryptDocument(doc, password)
}

// DecryptDocument opens + decodes an encrypted document.
func (s *Service) DecryptDocument(blob []byte, password string) (Document, error) {
	return DecryptDocument(blob, password)
}

// Apply writes a (conflict-resolved) restore plan into store.
func (s *Service) Apply(ctx context.Context, store *data.Store, plan Plan) (*Journal, error) {
	return Apply(ctx, store, plan)
}

// Undo rolls back a previously applied journal.
func (s *Service) Undo(ctx context.Context, store *data.Store, journal *Journal) error {
	return Undo(ctx, store, journal)
}

// Upload merges local into the remote document over WebDAV and, when a
// password is supplied, stores the result as an encrypted package.
func (s *Service) Upload(ctx context.Context, cfg Config, local Document, password string, now time.Time) (Document, error) {
	if s == nil || s.Client == nil || !cfg.Valid() {
		return Document{}, &WebDAVError{Kind: ErrNotConfigured}
	}
	if password == "" {
		return UploadMerge(ctx, s.Client, cfg, local, now)
	}
	// Encrypted path: fetch + merge plaintext first, then seal before writing.
	remoteText, err := s.Client.Get(ctx, cfg.URL, cfg.User, cfg.Password)
	if err != nil {
		var davErr *WebDAVError
		if !asWebDAV(err, &davErr, ErrNotFound) {
			return Document{}, err
		}
		remoteText = ""
	}
	remote := NewDocument()
	remote.Kind = local.Kind
	if remoteText != "" {
		if remote, err = Decode(remoteText); err != nil {
			// A remote encrypted document cannot be merged without its password.
			return Document{}, err
		}
	}
	merged := MergeDocuments(local, remote, now)
	blob, err := EncryptDocument(merged, password)
	if err != nil {
		return Document{}, err
	}
	if err := s.Client.Put(ctx, cfg.URL, cfg.User, cfg.Password, string(blob)); err != nil {
		return Document{}, err
	}
	return merged, nil
}

// Download fetches the remote backup, decrypting with password when given.
func (s *Service) Download(ctx context.Context, cfg Config, password string) (Document, error) {
	if s == nil || s.Client == nil || !cfg.Valid() {
		return Document{}, &WebDAVError{Kind: ErrNotConfigured}
	}
	text, err := s.Client.Get(ctx, cfg.URL, cfg.User, cfg.Password)
	if err != nil {
		return Document{}, err
	}
	if password != "" {
		return DecryptDocument([]byte(text), password)
	}
	return Decode(text)
}

// asWebDAV reports whether err is a *WebDAVError of want kind (used to treat a
// missing remote file as "empty").
func asWebDAV(err error, target **WebDAVError, want ErrorKind) bool {
	de, ok := err.(*WebDAVError)
	if !ok {
		return false
	}
	*target = de
	return de.Kind == want
}
