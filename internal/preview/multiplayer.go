package preview

import (
	_ "embed"
	"net/http"
)

//go:embed assets/room-hub.mjs
var roomHubMJS []byte

//go:embed assets/room-worker.mjs
var roomWorkerMJS []byte

//go:embed assets/room-bridge.js
var roomBridgeJS []byte

//go:embed assets/multiplayer.html
var multiplayerHTML []byte

//go:embed assets/room-local.mjs
var embeddedRoomLocalMJS []byte

func registerMultiplayerRoutes(mux *http.ServeMux) {
	serveBytes := func(contentType string, body []byte) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", contentType)
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(body)
		}
	}
	mux.HandleFunc("/__hr_preview/multiplayer", serveBytes("text/html; charset=utf-8", multiplayerHTML))
	mux.HandleFunc("/__hr_preview/room-hub.mjs", serveBytes("text/javascript; charset=utf-8", roomHubMJS))
	mux.HandleFunc("/__hr_preview/room-worker.mjs", serveBytes("text/javascript; charset=utf-8", roomWorkerMJS))
	mux.HandleFunc("/__hr_preview/room-bridge.js", serveBytes("text/javascript; charset=utf-8", roomBridgeJS))
	mux.HandleFunc("/__hr_preview/room-local.mjs", serveBytes("text/javascript; charset=utf-8", embeddedRoomLocalMJS))
}
