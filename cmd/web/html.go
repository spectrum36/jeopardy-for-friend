package main

import (
	"bytes"
	"html/template"
	"io/fs"
	"net/http"
	"time"
)

type htmlRenderer struct {
	templFS      fs.FS
	sharedTempls *template.Template
}

func newRenderer(templFS fs.FS, sharedTempls ...string) (*htmlRenderer, error) {
	funcs := template.FuncMap{
		"now": time.Now,
	}

	st, err := template.New("").Funcs(funcs).ParseFS(templFS, sharedTempls...)
	if err != nil {
		return nil, err
	}

	r := &htmlRenderer{
		templFS:      templFS,
		sharedTempls: st,
	}

	return r, nil

}

func (h *htmlRenderer) parse(data any, templName string, addTempls ...string) (*bytes.Buffer, error) {
	ts, err := h.sharedTempls.Clone()
	if err != nil {
		return nil, err
	}

	if len(addTempls) > 0 {
		ts, err = ts.ParseFS(h.templFS, addTempls...)
		if err != nil {
			return nil, err
		}
	}

	buf := new(bytes.Buffer)

	err = ts.ExecuteTemplate(buf, templName, data)
	if err != nil {
		return nil, err
	}


	return buf, nil
}

func (h *htmlRenderer) render(w http.ResponseWriter, status int, data any, templName string, addTempls ...string) error {
	
	buf, err := h.parse(data, templName, addTempls...)
	if err != nil {
		return err
	}
	
	w.WriteHeader(status)
	buf.WriteTo(w)

	return nil
}
