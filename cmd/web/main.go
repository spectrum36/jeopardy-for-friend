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
)

type Role string

const (
	Admin   Role = "admin"
	Player  Role = "player"
	Display Role = "display"
)

// question types
type QuestionType string

const (
	Standard  QuestionType = ""
	Mosaic    QuestionType = "mosaic"
	Quicktime QuestionType = "quicktime"
)

// actions
type Action string

const (
	ActIntro      Action = "intro"
	ActReqState   Action = "req_state"
	ActRegister   Action = "register"
	ActStartIntro Action = "start_intro"
	ActGridSelect Action = "grid_select"
	ActGridShow   Action = "grid_show"
	ActGridReturn Action = "grid_return"
)

// state values
type State string

const (
	Buzzed     State = "buzzed"
	Final      State = "final_jeopardy"
	GridReturn State = "grid_return"
	GridSelect State = "grid_select"
	GridShow   State = "grid_show"
	Intro      State = "category_show"
	Over       State = "game_over"
	Reveal     State = "reveal"
	Starting   State = "init"
	Unlock     State = "unlock"
)

// event values, these get sent to the client to trigger rendering
type EventType string

const (
	EvBuzz        EventType = "buzzer_pressed"
	EvCorrect     EventType = "correct_answer"
	EvEnd         EventType = "game_finished"
	EvFinal       EventType = "final_jeopardy_initiated"
	EvGridReturn  EventType = "returned_to_grid"
	EvGridSelect  EventType = "grid_space_selected"
	EvGridShow    EventType = "grid_shown"
	EvHideSecret  EventType = "secret_hidden"
	EvIncorrect   EventType = "incorrect_answer"
	EvInit        EventType = "init_screen_shown"
	EvName        EventType = "name_inputted"
	EvNameChange  EventType = "player_name_change"
	EvReset       EventType = "game_restarted"
	EvShowImage   EventType = "image_shown"
	EvShowSecret  EventType = "secret_revealed"
	EvStart       EventType = "game_started"
	EvStateUpdate EventType = "state_update"
	EvTeamAssign  EventType = "player_added_to_team"
	EvTeamChange  EventType = "team_name_changed"
	EvTeamCreate  EventType = "team_created"
	EvTeamName    EventType = "team_name_added"
	EvUnanswered  EventType = "nobody_got_it_right"
	EvUndoBuzzer  EventType = "rearmed_buzzer"
	EvUndoSelect  EventType = "undid_grid_selection"
	EvUndoRuling  EventType = "undone_ruling"
	EvUnlock      EventType = "buzzer_unlocked"
)

type Event struct {
	Seq      uint64    `json:"seq"`
	Kind     EventType `json:"type"`
	Target   uint64    `json:"target,omitempty"`
	Col      int       `json:"col,omitempty"`
	Row      int       `json:"row,omitempty"`
	Client   string    `json:"client,omitempty"`
	Amount   string    `json:"amount,omitempty"`
	Team     string    `json:"team,omitempty"`
	Question *Question `json:"question,omitempty"`
}

type Outbound struct {
	Seq   uint64 `json:"seq"`
	Event *Event `json:"event,omitempty"`
	Game  *Game  `json:"game,omitempty"`
	Col   int    `json:"q_col,omitempty"`
	Row   int    `json:"q_row,omitempty"`
	Role  Role   `json:"role,omitempty"`
}

// inbound json package
type Inbound struct {
	Id     string `json:"tab_id"`
	Kind   Action `json:"kind"`
	Col    int    `json:"q_col"`
	Row    int    `json:"q_row"`
	Amount int    `json:"amount"`
	Answer bool   `json:"answer"`
	Player string `json:"player"`
	Team   string `json:"team"`
	Role   Role
	Out    chan Outbound
}

// the megastruct, this holds all of the program data
type Data struct {
	Config `yaml:"config"`
	Cat    []Cat `yaml:"jeopardy"`
	Client map[string]*Client
	Game   *Game
	In     chan Inbound
	html   *htmlRenderer
	Log    []Event
}

type Config struct {
	Buzzer string `yaml:"buzzer"`
}

// game stuff, gets reset by the reset function, I can't think of a better way to store teams
type Game struct {
	Seq      uint64           `json:"seq"`
	Answered [][]int          `json:"answered"`
	State    State            `json:"state"`
	Buzzer   bool             `json:"buzzer"`
	Team     map[string]*Team `json:"team"`
}

type Team struct {
	Name   string   `json:"name"`
	Score  int      `json:"score"`
	Member []string `json:"member"`
}

type Client struct {
	Out  chan Outbound
	Name string
	Role Role
	Team string
}

type Cat struct {
	Secret    bool        `yaml:"secret"`
	Name      string      `yaml:"name"`
	Questions []*Question `yaml:"questions"`
}

type Question struct {
	Type     QuestionType `yaml:"type"`
	Amount   int          `yaml:"amount"`
	Question string       `yaml:"question"`
	Answer   string       `yaml:"answer"`
	Image    Image        `yaml:"image,omitempty"`
}

type Image struct {
	Clue   string   `yaml:"clue"`
	Reveal string   `yaml:"reveal"`
	Mosaic []string `yaml:"mosaic"`
}

// initializes the data struct
func newData() *Data {
	h, err := newRenderer(assets.HtmlFiles, "base.tmpl", "partials/*.tmpl")
	if err != nil {
		panic(err)
	}
	d := &Data{
		Client: make(map[string]*Client),
		In:     make(chan Inbound, 64),
		html:   h,
		Game: &Game{
			Team:  make(map[string]*Team),
			State: Starting,
		},
	}
	return d
}

func (d *Data) render(id string, o Outbound, ev *Event) {
	o.Game = d.Game
	o.Seq = d.Game.Seq
	o.Event = ev
	select {
	case d.Client[id].Out <- o:
	default:
		<-d.Client[id].Out
		d.Client[id].Out <- o
	}
}

func (d *Data) game(w http.ResponseWriter, r *http.Request) {
	err := d.html.render(w, 200, d, "base", "pages/game.tmpl")
	if err != nil {
		http.Error(w, http.StatusText(500), 500)
		fmt.Println(err)
		return
	}

}

func (d *Data) admin(w http.ResponseWriter, r *http.Request) {
	err := d.html.render(w, 200, d, "base", "pages/admin.tmpl")
	if err != nil {
		http.Error(w, http.StatusText(500), 500)
		fmt.Println(err)
		return
	}

}

// sends json package to client for rendering
func (d *Data) player(w http.ResponseWriter, r *http.Request) {
	err := d.html.render(w, 200, d, "base", "pages/player.tmpl")
	if err != nil {
		http.Error(w, http.StatusText(500), 500)
		fmt.Println(err)
		return
	}
}

// sends to all clients, leave the oppurtunity for single client rendering
func (d *Data) send(o Outbound, ev Event) {
	for id, c := range d.Client {
		o.Role = c.Role
		d.render(id, o, &ev)
	}
}

// websocket handler, it makes sure the client connecting has a uuid, assigns the client an outbound channel, then concurrently reads from and writes to the websocket
func (d *Data) wsHandle(w http.ResponseWriter, r *http.Request) {
	fmt.Println("websocket connection attempted")
	q := r.URL.Query()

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

	switch {
	case q.Has("role"):
		a := Inbound{
			Kind: ActRegister,
			Id:   id,
			Out:  out,
		}
		switch q.Get("role") {
		case "admin":
			a.Role = Admin
		case "display":
			a.Role = Display
		case "player":
			a.Role = Player
		default:
			fmt.Println("malformed role")
			err := conn.Close(websocket.StatusPolicyViolation, "malformed role")
			close(out)
			if err != nil {
				fmt.Println(err)
				return
			}
		}

		d.In <- a
	default:
		fmt.Println("no role")
		err := conn.Close(websocket.StatusPolicyViolation, "no role")
		if err != nil {
			fmt.Println(err)
		}
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	a := Inbound{
		Kind: ActReqState,
		Id:   id,
	}
	d.In <- a

	go func() {
		defer cancel()
		var a Inbound
		for {
			err := wsjson.Read(ctx, conn, &a)
			if err != nil {
				return
			}
			a.Id = id
			select {
			case <-ctx.Done():
				return
			case d.In <- a:
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case m, ok := <-out:
			if ok {
				err = wsjson.Write(ctx, conn, m)
				if err != nil {
					fmt.Println(err)
				}
			} else {
				fmt.Println("out channel closed")
				return
			}
		}
	}
}

func (d *Data) step(ev Event) (Event, bool) {
	g := d.Game

	switch ev.Kind {
	case EvGridReturn:
		if g.State == GridSelect || g.State == Reveal || g.State == GridShow {
			g.State = GridReturn
		} else {
			return ev, false
		}
	case EvGridSelect:
		if g.State != GridReturn && g.State != GridShow {
			return ev, false
		}
		g.State = GridSelect
	case EvGridShow:
		if g.State != Intro {
			return ev, false
		}
		g.State = GridShow
	case EvCorrect:
		if g.State != Buzzed {
			return ev, false
		}
		g.State = Reveal
	case EvUnanswered:
		if g.State != Unlock && g.State != GridSelect {
			return ev, false
		}
		g.State = Reveal
	case EvIncorrect:
		if g.State != Buzzed {
			return ev, false
		}
		g.State = Unlock
	}

	g.Seq++
	ev.Seq = g.Seq
	d.Log = append(d.Log, ev)
	return ev, true
}

// the megaswitch, the entire game lives here
func (d *Data) backend() {
	for i := range d.In {
		o := Outbound{}

		switch i.Kind {
		case ActRegister:
			_, ok := d.Client[i.Id]
			if ok {
				d.Client[i.Id].Role = i.Role
				close(d.Client[i.Id].Out)
				d.Client[i.Id].Out = i.Out
			} else {
				d.Client[i.Id] = &Client{Role: i.Role, Out: i.Out}
			}
		case ActReqState:
			ev := Event{Kind: EvStateUpdate, Seq: d.Game.Seq}
			d.render(i.Id, o, &ev)
		case ActGridReturn:
			ev := Event{Kind: EvGridReturn}
			ev, ok := d.step(ev)
			if !ok {
				break
			}
			d.send(o, ev)
		case ActGridSelect:
			if d.Client[i.Id].Role != Admin {
				break
			}
			o = Outbound{Row: i.Row, Col: i.Col}
			ev := Event{Kind: EvGridSelect, Row: i.Row, Col: i.Col}
			ev, ok := d.step(ev)
			if !ok {
				break
			}
			d.send(o, ev)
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

	go d.backend()
	fmt.Println("server up")
	if err := srv.Serve(l); err != nil {
		panic(err)
	}
}
