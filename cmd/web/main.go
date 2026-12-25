package main

import (
	"context"
	"fmt"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/goccy/go-yaml"
	"jeopardy/assets"
	"net"
	"net/http"
	"os"
	"sync"
)

type Action struct {
	Headers map[string]string `json:"headers"`
	Action  string            `json:"action"`
}

type Outbound struct {
	Content string `json:"content"`
	Target  string `json:"target"`
	Swap    string `json:"swap"`
	Select  string `json:"select"`
}

type Data struct {
	Jep    []Cat `yaml:"jeopardy"`
	mu     sync.RWMutex
	Client map[string]*Client
	Team   map[string]*Team
	State  int
	In     chan Action
	html   *htmlRenderer
}

type Team struct {
	Name  string
	Score int
}

type Client struct {
	Out     chan Outbound
	Name    string
	Team    Team
	IsAdmin bool
	IsGame  bool
}

type Cat struct {
	Name      string     `yaml:"name"`
	Questions []Question `yaml:"questions"`
}

type Question struct {
	Amount   int    `yaml:"amount"`
	Question string `yaml:"question"`
	Answer   string `yaml:"answer"`
	Image    string `yaml:"image"`
	Answered bool
}

func newConf() *Data {
	h, err := newRenderer(assets.HtmlFiles, "base.tmpl", "partials/*.tmpl")
	if err != nil {
		panic(err)
	}
	d := &Data{
		Client: make(map[string]*Client),
		Team:   make(map[string]*Team),
		In:     make(chan Action, 16),
		html:   h,
	}
	return d
}

func (c *Data) game(w http.ResponseWriter, r *http.Request) {
	err := c.html.render(w, 200, c, "base", "pages/game.tmpl")
	if err != nil {
		http.Error(w, http.StatusText(500), 500)
		panic(err)
	}

}

func (c *Data) admin(w http.ResponseWriter, r *http.Request) {

}

func (c *Data) player(w http.ResponseWriter, r *http.Request) {

}

func (c *Data) wsHandle(w http.ResponseWriter, r *http.Request) {
	fmt.Println("websocket connection attempted")
	q := r.URL.Query()

	for key, values := range q {
		fmt.Println(key, values)
	}

	var id string
	if q.Has("tab_id") {
		id = q.Get("tab_id")
	} else {
		fmt.Println("no uuid")
		http.Error(w, "no uuid", http.StatusBadRequest)
		return
	}

	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		fmt.Printf("accept error: %v", err)
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "fuck outta here")

	out := make(chan Outbound, 16)
	_, ok := c.Client[id]
	c.mu.Lock()
	switch {
	case ok:
		c.Client[id].Out = out
	case q.Has("admin"):
		c.Client[id] = &Client{Out: out, IsAdmin: true}
	case q.Has("game"):
		c.Client[id] = &Client{Out: out, IsGame: true}
		fmt.Println("accepted game websocket")
	case q.Has("player"):
		c.Client[id] = &Client{Out: out}
	default:
		conn.Close(websocket.StatusPolicyViolation, "no role")
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	ctx, cancel := context.WithCancel(r.Context())

	defer cancel()

	go func() {
		defer cancel()
		var a Action
		for {
			err := wsjson.Read(ctx, conn, &a)
			fmt.Println("got json package")
			if err != nil {
				return
			}

			select {
			case <-ctx.Done():
				return
			case c.In <- a:
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case m := <-out:
			wsjson.Write(ctx, conn, m)
		}
	}
}

func (c *Data) backend() {

	for i := range c.In {
		fmt.Println(i)
	}

}

func main() {
	c := newConf()
	f, err := os.ReadFile("configs/questions.yaml")
	if err != nil {
		panic(err)
	}
	err = yaml.Unmarshal(f, c)
	if err != nil {
		panic(err)
	}

	c.Jep[1].Questions[0].Answered = true

	fs := http.FileServerFS(assets.StaticFiles)

	mux := http.NewServeMux()

	mux.Handle("GET /static/", http.StripPrefix("/static", fs))
	mux.HandleFunc("/player", c.player)
	mux.HandleFunc("/main", c.game)
	mux.HandleFunc("/admin", c.admin)
	mux.HandleFunc("GET /ws", c.wsHandle)

	srv := &http.Server{Handler: mux}

	l, err := net.Listen("tcp", ":8080")
	if err != nil {
		panic(err)
	}
	defer l.Close()

	go srv.Serve(l)
	fmt.Println("server up")
	c.backend()
}
