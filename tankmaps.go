package main

import (
	"errors"
	"io"
	"io/fs"
	"main/lib/shadowres"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/rs/zerolog/log"
)

var (
	minimapImageRegexp = regexp.MustCompile(`^[0-9a-f]{64}\.png$`)
	minimapLevelRegexp = regexp.MustCompile(`^levels/[A-Za-z0-9_-]+\.bin$`)
)

func minimapURL(level, size string) string {
	t, ok := gameResources.TankMaps[level]
	if !ok {
		return ""
	}
	return "/minimap/" + size + "/" + t.Image + ".png"
}

func serveMinimap(w http.ResponseWriter, r *http.Request) {
	size, k := r.PathValue("size"), r.PathValue("k")
	if !slices.Contains(shadowres.MinimapSizes, size) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if !minimapImageRegexp.MatchString(k) {
		level := strings.TrimSuffix(k, ".png")
		if !minimapLevelRegexp.MatchString(level) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		u := minimapURL(level, size)
		if u == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Add("Cache-Control", "no-cache")
		w.Header().Add("Location", u)
		w.WriteHeader(http.StatusFound)
		return
	}
	f, err := gameResources.OpenMinimap(size, strings.TrimSuffix(k, ".png"))
	if errors.Is(err, fs.ErrNotExist) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if err != nil {
		log.Err(err).Str("image", k).Msg("open minimap")
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	defer func() {
		if err := f.Close(); err != nil {
			log.Err(err).Str("image", k).Msg("close minimap")
		}
	}()
	w.Header().Add("Content-Type", "image/png")
	w.Header().Add("Cache-Control", "public, max-age=31536000, immutable")
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, f); err != nil {
		log.Err(err).Str("image", k).Msg("send minimap")
	}
}
