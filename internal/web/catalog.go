package web

import (
	"errors"
	"net/http"

	"github.com/gundestrup/DiscSelector-flow/internal/catalog"
)

// errNotHere keeps others on the network from looking through the folders of
// this computer, for when -addr lets them in.
var errNotHere = errors.New("this can only be done when the program listens on this computer alone")

func (s *Server) folders(r *http.Request) (any, error) {
	if !s.loopback {
		return nil, errNotHere
	}
	return catalog.Browse(r.URL.Query().Get("path"))
}

type place struct{ Folder, Name string }

// change runs one of the changes of catalog and answers with what is open now.
func (s *Server) change(r *http.Request, do func(place) error) (any, error) {
	if !s.loopback {
		return nil, errNotHere
	}
	p, err := decode[place](r)
	if err != nil {
		return nil, err
	}
	if err := do(p); err != nil {
		return nil, err
	}
	return s.cat.Info(), nil
}

func (s *Server) openCatalog(r *http.Request) (any, error) {
	return s.change(r, func(p place) error { return s.cat.Open(p.Folder) })
}

func (s *Server) createCatalog(r *http.Request) (any, error) {
	return s.change(r, func(p place) error { return s.cat.Create(p.Folder, p.Name) })
}

func (s *Server) forgetCatalog(r *http.Request) (any, error) {
	return s.change(r, func(p place) error { return s.cat.Forget(p.Folder) })
}
