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
	Id      string            `json:"tab_id"`
	Action  string            `json:"action"`
	Col     int               `json:"q_col"`
	Row     int               `json:"q_row"`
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
	Out  chan Outbound
	Name string
	Team Team
	Role string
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
	err := c.html.render(w, 200, c, "base", "pages/admin.tmpl")
	if err != nil {
		http.Error(w, http.StatusText(500), 500)
		panic(err)
	}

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
		if q.Has("admin") {
			c.Client[id].Role = "admin"
		} else if q.Has("game") {
			c.Client[id].Role = "game"
		} else if q.Has("player") {
			c.Client[id].Role = "player"
		}
		c.Client[id].Out = out
	case q.Has("admin"):
		c.Client[id] = &Client{Out: out, Role: "admin"}
	case q.Has("game"):
		c.Client[id] = &Client{Out: out, Role: "game"}
	case q.Has("player"):
		c.Client[id] = &Client{Out: out, Role: "player"}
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
			if err != nil {
				return
			}
			a.Id = id
			select {
			case <-ctx.Done():
				fmt.Println("read closed")
				return
			case c.In <- a:
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			fmt.Println("write closed")
			return
		case m := <-out:
			wsjson.Write(ctx, conn, m)
		}
	}
}

func (c *Data) buzzer() {
	for a := range c.In {
		if a.Action == "buzz" {
			break
		} else if a.Action == "return-to-grid" || a.Action == "show-answer" {
			return
		}
	}

	for id := range c.Client {
		switch c.Client[id].Role {
		case "admin":

		case "player":

		default:

		}
	}
}

func (c *Data) backend() {
	var o Outbound
	for i := range c.In {
		switch i.Action {
		case "grid-select":
			for id := range c.Client {
				q := c.Jep[i.Col].Questions[i.Row]
				p := fmt.Sprintf(`
				<div id="%d-%d" class="cell expanded" hx-swap-oob="outerHTML transition:true" style="view-transition-name: %d-%d">
				<div><h3>%s for $%d:</h3></div>
				<div><p>%s</p></div>
				`, i.Col, i.Row, i.Col, i.Row, c.Jep[i.Col].Name, q.Amount, q.Question)
				switch c.Client[id].Role {
				case "admin":
					p = p + fmt.Sprintf(`
						<div><h6>Answer:<h6></div>
						<div><p>%s<p></div>
						<div id="admin-buttons">
							<button type="button" id="activate-buzzer" hx-ws:send hx-vals='{"action": "unlock-buzzer"}'>unlock buzzers</button>
							<button type="button" id="return-button" hx-ws:send hx-vals='{"action": "return-to-grid"}'>return to grid</button>
						</div>
				`, q.Answer)
				case "player":
					p = p + fmt.Sprintf("penis placeholder")
				default:
					p = p + "</div>"
				}
				o = Outbound{Content: p}
				c.Client[id].Out <- o
			}
		case "return-to-grid":
			for id := range c.Client {
				o = Outbound{Content: fmt.Sprintf(`<div id="%d-%d" class="cell" hx-swap-oob="outerHTML transition:true"></div>`, i.Col, i.Row)}
				c.Client[id].Out <- o
			}
		case "unlock-buzzer":
			go c.buzzer()
		}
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
