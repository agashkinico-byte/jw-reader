package server

import (
	"context"
	"net/http"
	"strings"
)

type routeParamsKey struct{}

type routeEntry struct {
	method   string
	prefix   bool
	rawPath  string
	segments []string
	handler  http.Handler
}

// miniRouter is a lightweight zero-dependency HTTP router supporting Go 1.22-style
// "METHOD /path/{param}" patterns while remaining 100% compatible with Go 1.16+
// (required for native macOS 10.12 Sierra Mach-O builds).
type miniRouter struct {
	routes []routeEntry
}

func newMiniRouter() *miniRouter {
	return &miniRouter{}
}

func (mr *miniRouter) Handle(pattern string, h http.Handler) {
	parts := strings.SplitN(strings.TrimSpace(pattern), " ", 2)
	method := ""
	p := pattern
	if len(parts) == 2 {
		method = strings.ToUpper(strings.TrimSpace(parts[0]))
		p = strings.TrimSpace(parts[1])
	}
	exactRoot := false
	if p == "/{$}" {
		p = "/"
		exactRoot = true
	}
	isPrefix := !exactRoot && len(p) > 1 && strings.HasSuffix(p, "/") && !strings.Contains(p, "{")
	var segs []string
	if !isPrefix {
		segs = splitPathSegments(p)
	}
	mr.routes = append(mr.routes, routeEntry{
		method:   method,
		prefix:   isPrefix,
		rawPath:  p,
		segments: segs,
		handler:  h,
	})
}

func (mr *miniRouter) HandleFunc(pattern string, fn http.HandlerFunc) {
	mr.Handle(pattern, fn)
}

func (mr *miniRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	reqPath := r.URL.Path
	if reqPath == "" {
		reqPath = "/"
	}
	reqSegs := splitPathSegments(reqPath)

	for _, rt := range mr.routes {
		if rt.method != "" && rt.method != r.Method {
			if !(rt.method == http.MethodGet && r.Method == http.MethodHead) {
				continue
			}
		}
		if rt.prefix {
			if strings.HasPrefix(reqPath, rt.rawPath) {
				rt.handler.ServeHTTP(w, r)
				return
			}
			continue
		}
		if len(rt.segments) != len(reqSegs) {
			continue
		}
		var params map[string]string
		matched := true
		for i, seg := range rt.segments {
			if len(seg) >= 2 && seg[0] == '{' && seg[len(seg)-1] == '}' {
				if params == nil {
					params = make(map[string]string, 2)
				}
				params[seg[1:len(seg)-1]] = reqSegs[i]
			} else if seg != reqSegs[i] {
				matched = false
				break
			}
		}
		if matched {
			if len(params) > 0 {
				r = r.WithContext(context.WithValue(r.Context(), routeParamsKey{}, params))
			}
			rt.handler.ServeHTTP(w, r)
			return
		}
	}
	http.NotFound(w, r)
}

func splitPathSegments(p string) []string {
	trimmed := strings.Trim(p, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

func pathParam(r *http.Request, name string) string {
	if m, ok := r.Context().Value(routeParamsKey{}).(map[string]string); ok {
		return m[name]
	}
	return ""
}
