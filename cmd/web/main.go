package main

import (
	"fmt"
	"github.com/coder/websocket"
	"github.com/goccy/go-yaml"
	"net"
	"net/http"
	"os"
	"sync"
	"main/assets"
)

type Action struct {
	Id     string `json:"tab_id"`
	Name   string `json:"name"`
	Action string `json:"action"`
}

type Data struct {
	Jep    []Cat `yaml:"jeopardy"`
	mu     sync.RWMutex
	Client map[string]*Client
	Team   map[string]*Team
	State int
}

type Team struct {
	Name  string
	Score int
}

type Client struct {
	Ws      chan string
	Name    string
	Team    Team
	IsAdmin bool
	IsGame  bool
}

type Cat struct {
	Name     string     `yaml:"name"`
	Question []Question `yaml:"questions"`
}

type Question struct {
	Amount   int    `yaml:"amount"`
	Question string `yaml:"question"`
	Answer   string `yaml:"answer"`
	Image    string `yaml:"image"`
	Answered bool
}

func newConf() *Data {
	return &Data{
		Client: make(map[string]*Client),
		Team:   make(map[string]*Team),
	}
}

func (c *Data) game(w http.ResponseWriter, r *http.Request) {

}

func (c *Data) admin(w http.ResponseWriter, r *http.Request) {

}

func (c *Data) player(w http.ResponseWriter, r *http.Request) {

}

func (c *Data) wsHandle(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		fmt.Printf("accept error: %v", err)
		return
	}
	defer conn.CloseNow()

	q := r.URL.Query()

	var id string
	if q.Has("tab_id") {
		id = q.Get("tab_id")
	} else {
		http.Error(w, "no uuid", http.StatusBadRequest)
		return
	}

	ch := make(chan string, 16)
	_, ok := c.Client[id]
	c.mu.Lock()
	switch {
	case ok:
		c.Client[id].Ws = ch
		c.mu.Unlock()
	case q.Has("admin"):
		c.Client[id] = &Client{Ws: ch, IsAdmin: true}
		c.mu.Unlock()
	case q.Has("game"):
		c.Client[id] = &Client{Ws: ch, IsGame: true}
		c.mu.Unlock()
	case q.Has("player"):
		c.Client[id] = &Client{Ws: ch}
		c.mu.Unlock()
	default:
		http.Error(w, "no client role", http.StatusBadRequest)
		return
	}
	
	select {
	case <- r.Context().Done():
		return
	case m := <- ch:
		m = "placeholder"
	}
}

func (c *Data) backend() {

}

func main() {
	c := newConf()
	f, err := os.ReadFile("configs/questions.yaml")
	if err != nil {
		panic(err)
	}
	err = yaml.Unmarshal(f, &c)
	if err != nil {
		panic(err)
	}

	fs := http.FileServerFS(assets.StaticFiles)

	mux := http.NewServeMux()

	mux.Handle("GET /static", http.StripPrefix("/static", fs))
	mux.HandleFunc("/player", c.player)
	mux.HandleFunc("/main", c.game)
	mux.HandleFunc("/admin", c.admin)
	mux.HandleFunc("/ws", c.wsHandle)

	srv := &http.Server{Handler: mux}

	l, err := net.Listen("tcp", ":8080")
	if err != nil {
		panic(err)
	}
	defer l.Close()

	go srv.Serve(l)

	c.backend()
}
