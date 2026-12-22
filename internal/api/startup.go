package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/wispborne/notus-swap/internal/autostart"
)

func (a *API) registerStartup(r *router) {
	r.handle("GET /notus/api/startup", "Whether notus-swap starts when the user signs in to Windows (Windows only).", a.getStartup)
	r.handle("PUT /notus/api/startup", `Turn "Start with Windows" on or off. Body: {"enabled": true | false}.`, a.putStartup)
}

// getStartup: GET /notus/api/startup
func (a *API) getStartup(w http.ResponseWriter, r *http.Request) {
	if a.Startup == nil {
		writeJSON(w, autostart.State{})
		return
	}
	writeJSON(w, a.Startup.State())
}

// putStartup: PUT /notus/api/startup with {"enabled": bool}.
func (a *API) putStartup(w http.ResponseWriter, r *http.Request) {
	var s struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&s); err != nil || s.Enabled == nil {
		http.Error(w, `Expected {"enabled": true} or {"enabled": false}`, http.StatusBadRequest)
		return
	}
	err := autostart.ErrUnsupported
	if a.Startup != nil {
		err = a.Startup.SetEnabled(*s.Enabled)
	}
	if errors.Is(err, autostart.ErrUnsupported) {
		http.Error(w, err.Error(), http.StatusNotImplemented)
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	a.Log.Info("start with Windows changed", "enabled", *s.Enabled)
	a.getStartup(w, r)
}
