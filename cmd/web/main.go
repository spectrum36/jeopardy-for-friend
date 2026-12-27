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

//inbound json package
type Action struct {
	Headers map[string]string `json:"headers"`
	Id      string            `json:"tab_id"`
	Action  string            `json:"action"`
	Col     int               `json:"q_col"`
	Row     int               `json:"q_row"`
	Amount  int               `json:"amount"`
}

//outbound json package
type Outbound struct {
	Content string `json:"content"`
	Target  string `json:"target"`
	Swap    string `json:"swap"`
	Select  string `json:"select"`
}

//the megastruct, this holds all of the program data
type Data struct {
	Jep    []Cat `yaml:"jeopardy"`
	mu     sync.RWMutex
	Client map[string]*Client
	Game   *Game
	In     chan Action
	html   *htmlRenderer
}

//game stuff, gets reset by the reset function, I can't think of a better way to store teams
type Game struct {
	State  int
	Buzzer bool
	Team   map[string]*Team
	Member map[string]*Team
}

type Team struct {
	Name string
	Score int
}

type Client struct {
	Out  chan Outbound
	Name string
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

//initializes the data struct
func newData() *Data {
	h, err := newRenderer(assets.HtmlFiles, "base.tmpl", "partials/*.tmpl")
	if err != nil {
		panic(err)
	}
	d := &Data{
		Client: make(map[string]*Client),
		In:     make(chan Action, 16),
		html:   h,
		Game: &Game{
			Team: make(map[string]*Team),
			Member: make(map[string]*Team),
		},
	}
	return d
}

func (d *Data) game(w http.ResponseWriter, r *http.Request) {
	err := d.html.render(w, 200, d, "base", "pages/game.tmpl")
	if err != nil {
		http.Error(w, http.StatusText(500), 500)
		panic(err)
	}

}

func (d *Data) admin(w http.ResponseWriter, r *http.Request) {
	err := d.html.render(w, 200, d, "base", "pages/admin.tmpl")
	if err != nil {
		http.Error(w, http.StatusText(500), 500)
		panic(err)
	}

}

func (d *Data) player(w http.ResponseWriter, r *http.Request) {

}

//websocket handler, it makes sure the client connecting has a uuid, assigns the client an outbound channel, then concurrently reads from and writes to the websocket
func (d *Data) wsHandle(w http.ResponseWriter, r *http.Request) {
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
	d.mu.Lock()
	_, ok := d.Client[id]
	switch {
	case ok:
		if q.Has("admin") {
			d.Client[id].Role = "admin"
		} else if q.Has("game") {
			d.Client[id].Role = "game"
		} else if q.Has("player") {
			d.Client[id].Role = "player"
		}
		d.Client[id].Out = out
		d.mu.Unlock()
	case q.Has("admin"):
		d.Client[id] = &Client{Out: out, Role: "admin"}
	case q.Has("game"):
		d.Client[id] = &Client{Out: out, Role: "game"}
	case q.Has("player"):
		d.Client[id] = &Client{Out: out, Role: "player"}
	default:
		conn.Close(websocket.StatusPolicyViolation, "no role")
		d.mu.Unlock()
		return
	}
	d.mu.Unlock()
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
			case d.In <- a:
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

//the megaswitch, the entire game lives here
func (d *Data) backend() {
	var o Outbound
	for i := range d.In {
		switch i.Action {
		//sends html fragment to select grid space and show it over entire screen
		case "grid-select":
			for id := range d.Client {
				q := d.Jep[i.Col].Questions[i.Row]
				p := fmt.Sprintf(`
				<div id="%d-%d" class="cell expanded" hx-swap-oob="outerHTML transition:true" style="view-transition-name: %d-%d">
				<div><h3>%s for $%d:</h3></div>
				<div><p>%s</p></div>
				`, i.Col, i.Row, i.Col, i.Row, d.Jep[i.Col].Name, q.Amount, q.Question)
				switch d.Client[id].Role {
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
				d.Client[id].Out <- o
			}
		case "return-to-grid":
			d.Game.Buzzer = false
			for id := range d.Client {
				o = Outbound{Content: fmt.Sprintf(`<div id="%d-%d" class="cell" hx-swap-oob="outerHTML transition:true"></div>`, i.Col, i.Row)}
				d.Client[id].Out <- o
			}
		case "unlock-buzzer":
			d.Game.Buzzer = true
			for id := range d.Client {
				switch d.Client[id].Role {
				case "admin":
					o = Outbound{Content: `<button type="button" id="activate-buzzer">buzzers unlocked</button>`}
					d.Client[id].Out <- o	
				case "player":

				default:

				}
			}
		case "buzzer":
			if !d.Game.Buzzer {
				break
			}
			d.Game.Buzzer = false
			for id := range d.Client {
				switch d.Client[id].Role {
				case "admin":

				case "player":

				default:

				}
			}

		case "add-team":

		case "add-to-team":

		case "correct":

		case "incorrect":

		case "nobody-got-it":

		case "set-name":

		case "reset":

		case "manual-points":

		case "start-game":

		case "change-team-name":

		case "change-player-name":

		}
	}
}

func main() {
	d := newData()
	f, err := os.ReadFile("configs/questions.yaml")
	if err != nil {
		panic(err)
	}
	err = yaml.Unmarshal(f, d)
	if err != nil {
		panic(err)
	}

	fs := http.FileServerFS(assets.StaticFiles)

	mux := http.NewServeMux()

	mux.Handle("GET /static/", http.StripPrefix("/static", fs))
	mux.HandleFunc("/player", d.player)
	mux.HandleFunc("/main", d.game)
	mux.HandleFunc("/admin", d.admin)
	mux.HandleFunc("GET /ws", d.wsHandle)

	srv := &http.Server{Handler: mux}

	l, err := net.Listen("tcp", ":8080")
	if err != nil {
		panic(err)
	}
	defer l.Close()

	go srv.Serve(l)
	fmt.Println("server up")
	d.backend()
}
