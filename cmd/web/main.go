package main

import (
	"fmt"
	"net"
	"net/http"
	"github.com/goccy/go-yaml"
	"github.com/coder/websocket"
	"os"
	"sync"
	"errors"
)

type Action struct {
	Id string `json:"tab_id"`
	Name string `json:"name"`
	Action string `json:"action"`
}

type Config struct {
	Jep []Cat `yaml:"jeopardy"`
	mu sync.RWMutex
	Client map[string]Client
	Team map[string]Team
}

type Team struct {
	Name string
	Score int
}

type Client struct {
	Ws *websocket.Conn
	Name string
	Team Team
	IsAdmin bool
	IsGame bool
}

type Cat struct {
	Name string `yaml:"name"`
	Question []Question `yaml:"questions"`
}

type Question struct {
	Amount int `yaml:"amount"`
	Question string `yaml:"question"`
	Answer string `yaml:"answer"`
	Image string `yaml:"image"`
	Answered bool
}

func newConf() *Config {
	return &Config{
		Client: make(map[string]Client),
		Team: make(map[string]Team),
	}
}

func getUUID(w http.ResponseWriter, r *http.Request) (string, error) {
	id := r.Header.Get("X-TAB-ID")
	if id == "" {
		http.Error(w, "missing tab id", http.StatusBadRequest)
		return "", errors.New("missing tab id")
	}
	return id, nil
}

func (c *Config) game(w http.ResponseWriter, r *http.Request) {

}

func (c *Config) admin(w http.ResponseWriter, r *http.Request) {

}

func (c *Config) player(w http.ResponseWriter, r *http.Request) {

}


func (c *Config) wsHandle(w http.ResponseWriter, r *http.Request) {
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

	c.mu.Lock()
	switch {
	case val, ok = c.Client[id]; ok:
		//do something to refresh state here
	case q.Has("admin"):
		c.Client[id] = Client{Ws: conn, IsAdmin: true}
		c.mu.Unlock()
	case q.Has("game"):
		c.Client[id] = Client{Ws: conn, IsGame: true}
		c.mu.Unlock()
	case q.Has("player"):
		c.Client[id] = Client{Ws: conn}
		c.mu.Unlock()
	default:
		http.Error(w, "no client role", http.StatusBadRequest)
		return
	}
}

func (c *Config) backend(){
		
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
	
	mux := http.NewServeMux()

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

