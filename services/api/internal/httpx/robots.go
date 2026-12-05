package httpx

import (
	"net/http"
)

const (
	HeaderRobotsTag   = "X-Robots-Tag"
	PathRobots        = "/robots.txt"
	headerContentType = "Content-Type"
	robotsNoIndex     = "noindex, nofollow"
	robotsDisallow    = "User-agent: *\nDisallow: /\n"
	contentTypeText   = "text/plain; charset=utf-8"
)

func NoIndex(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(HeaderRobotsTag, robotsNoIndex)
		next.ServeHTTP(w, r)
	})
}

func Robots(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set(headerContentType, contentTypeText)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(robotsDisallow))
}
