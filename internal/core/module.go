package core

import (
	"net/http"

	"github.com/egoist/mygo/ui"
)

// Deps is the shared runtime environment handed to each module on Init.
type Deps struct {
	Store   *Store
	HTTP    *http.Client
	DataDir string
}

// Module is implemented by comic, music and novel. View is called on the UI
// thread; implementations must build the frame from their own state and never
// retain the *ui.Context in a struct field.
type Module interface {
	ID() string
	Name() string
	Init(Deps) error
	View(c *ui.Context)
}
