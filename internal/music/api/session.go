package api

import (
	"context"

	"github.com/rinnki-L/mimao/internal/music/client"
)

// Session is the shared transport + identity seam used by every endpoint
// group (MusicSession in api/session.dart).
type Session struct {
	Client       *client.Client
	EnsureDevice func(context.Context) (client.Identity, error)
	LoadIdentity func() (client.Identity, error)
	SaveIdentity func(client.Identity) error
}

// RequireAccount enforces login for account-only endpoints (cloudlist::account).
func RequireAccount(id client.Identity) error {
	if id.UserID == 0 || id.Token == "" {
		return client.NewAPIError(client.KindAuthentication, "请先登录")
	}
	return nil
}

// DeviceBootstrap owns the cached identity and ensures dfid registration.
// RegisterDevice is injectable so tests never hit the network.
type DeviceBootstrap struct {
	Client   *client.Client
	Store    client.IdentityStore
	Register func(context.Context, *client.Client, client.Identity) (string, error)
	identity *client.Identity
}

// LoadIdentity reads the cached identity, else the store, else empty.
func (b *DeviceBootstrap) LoadIdentity() (client.Identity, error) {
	if b.identity != nil {
		return *b.identity, nil
	}
	id, err := b.Store.Load()
	if err != nil {
		return client.EmptyIdentity(), err
	}
	if id == nil {
		empty := client.EmptyIdentity()
		b.identity = &empty
		return empty, nil
	}
	b.identity = id
	return *id, nil
}

// SaveIdentity is the single write point for account/device updates.
func (b *DeviceBootstrap) SaveIdentity(id client.Identity) error {
	copyID := id
	b.identity = &copyID
	return b.Store.Save(id)
}

// EnsureDevice generates an anonymous identity if needed and upgrades the '-'
// dfid via register_dev. Both steps are persisted immediately.
func (b *DeviceBootstrap) EnsureDevice(ctx context.Context) (client.Identity, error) {
	id, err := b.LoadIdentity()
	if err != nil {
		return client.Identity{}, err
	}
	if id.GUID == "" || id.Mid == "" {
		id = client.AnonymousIdentity(nil)
		if err := b.SaveIdentity(id); err != nil {
			return client.Identity{}, err
		}
	}
	if id.NeedsDeviceRegistration() {
		register := b.Register
		if register == nil {
			register = func(ctx context.Context, c *client.Client, id client.Identity) (string, error) {
				registered, err := RegisterDevice(ctx, c, id, "", nil)
				if err != nil {
					return "", err
				}
				return registered.Dfid, nil
			}
		}
		dfid, err := register(ctx, b.Client, id)
		if err != nil {
			return client.Identity{}, err
		}
		id = id.WithDfid(dfid)
		if err := b.SaveIdentity(id); err != nil {
			return client.Identity{}, err
		}
	}
	return id, nil
}

// Session returns the Session view of this bootstrap.
func (b *DeviceBootstrap) Session() *Session {
	return &Session{
		Client:       b.Client,
		EnsureDevice: b.EnsureDevice,
		LoadIdentity: b.LoadIdentity,
		SaveIdentity: b.SaveIdentity,
	}
}
