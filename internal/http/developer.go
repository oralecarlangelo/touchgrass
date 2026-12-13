package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	nethttp "net/http"
	"strings"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/service"
)

func decodeDeveloper(w nethttp.ResponseWriter, r *nethttp.Request, target any) bool {
	decoder := json.NewDecoder(nethttp.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()

	return decoder.Decode(target) == nil && errors.Is(decoder.Decode(new(any)), io.EOF)
}

func (s *Server) developerAdmin(action string) nethttp.HandlerFunc {
	return func(w nethttp.ResponseWriter, r *nethttp.Request) {
		w.Header().Set("Cache-Control", "no-store")

		if s.developer == nil {
			writeJSON(w, s.logger, nethttp.StatusOK, map[string]bool{"disabled": true})
			return
		}

		var (
			out any
			err error
		)
		if action == "" {
			out, err = s.developer.Overview(r.Context())
		} else {
			var in service.Management
			if !decodeDeveloper(w, r, &in) {
				nethttp.Error(w, "invalid request", nethttp.StatusBadRequest)
				return
			}

			out, err = s.developer.Manage(r.Context(), subjectFrom(r).Username, action, r.PathValue("id"), in)
		}

		if err != nil {
			writeError(w, s.logger, err, "Check the service, account, permissions and current revision.", "developer_request_failed", nethttp.StatusConflict)
			return
		}

		writeJSON(w, s.logger, nethttp.StatusOK, out)
	}
}

func (s *Server) startTools(ctx context.Context) (func(), error) {
	var lc net.ListenConfig

	listener, err := lc.Listen(ctx, "tcp4", "127.0.0.1:8100")
	if err != nil {
		return nil, err
	}

	mux := nethttp.HandlerFunc(s.tool)

	srv := &nethttp.Server{Handler: mux, ReadHeaderTimeout: readTimeout, ReadTimeout: readTimeout, WriteTimeout: writeTimeout, IdleTimeout: idleTimeout}
	go func() {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, nethttp.ErrServerClosed) {
			s.logger.Error("developer listener stopped", "error", err)
		}
	}()

	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()

		if err := srv.Shutdown(ctx); err != nil {
			s.logger.Error("stopping developer listener", "error", err)
		}
	}, nil
}

func (s *Server) tool(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "no-store")

	if r.URL.Path == "/installation" && r.Method == nethttp.MethodGet {
		s.installation(w, r)
		return
	}

	name, match := strings.CutPrefix(r.URL.Path, "/tools/")
	if !match || r.Method != nethttp.MethodPost || strings.Contains(name, "/") {
		nethttp.NotFound(w, r)
		return
	}

	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || r.Header.Get("Origin") != "" || r.Header.Get("Cookie") != "" || r.URL.RawQuery != "" {
		nethttp.Error(w, "grant required", nethttp.StatusUnauthorized)
		return
	}

	var input service.ToolInput
	if !decodeDeveloper(w, r, &input) {
		nethttp.Error(w, "invalid arguments", nethttp.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	result, err := s.developer.Call(ctx, token, name, input)
	if err != nil {
		nethttp.Error(w, "check grant, scope, limits and inputs", nethttp.StatusForbidden)
		return
	}

	data, err := json.Marshal(result)
	if err != nil || len(data) > 65536 {
		nethttp.Error(w, "reduce result size", nethttp.StatusUnprocessableEntity)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	if _, err = w.Write(data); err != nil {
		s.logger.Warn("developer response interrupted")
	}
}

func (s *Server) installation(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Header.Get("Origin") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.URL.RawQuery != "" {
		nethttp.NotFound(w, r)
		return
	}

	id, err := s.developer.Installation(r.Context())
	if err != nil {
		nethttp.Error(w, "installation unavailable", nethttp.StatusServiceUnavailable)
		return
	}

	writeJSON(w, s.logger, nethttp.StatusOK, map[string]string{"installation": id})
}
