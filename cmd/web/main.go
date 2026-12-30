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
	"slices"
	"strings"
	"path"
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
	Reset      State = "reset"
	Reveal     State = "reveal"
	Starting   State = "init"
	Unlock     State = "unlock"
)

// event values, these get sent to the client to trigger rendering
type EventType string

const (
	EvPass         EventType = "ev_pass"
	EvBuzz         EventType = "ev_buzz"
	EvCorrect      EventType = "ev_correct"
	EvEnd          EventType = "ev_end"
	EvFinal        EventType = "ev_final"
	EvGridReturn   EventType = "ev_grid_refurn"
	EvGridSelect   EventType = "ev_grid_select"
	EvGridShow     EventType = "ev_grid_show"
	EvHideSecret   EventType = "ev_hide_secret"
	EvIncorrect    EventType = "ev_incorrect"
	EvInit         EventType = "ev_init"
	EvName         EventType = "ev_name"
	EvNameChange   EventType = "ev_name_change"
	EvRegister     EventType = "ev_register"
	EvReset        EventType = "ev_reset"
	EvShowImage    EventType = "ev_show_image"
	EvShowSecret   EventType = "ev_show_secret"
	EvStart        EventType = "ev_start"
	EvStateRequest EventType = "ev_state_request"
	EvTeamAssign   EventType = "ev_team_assign"
	EvTeamChange   EventType = "ev_team_change"
	EvTeamCreate   EventType = "ev_team_create"
	EvTeamName     EventType = "ev_team_name"
	EvUnanswered   EventType = "ev_unanswered"
	EvUndo         EventType = "ev_undo"
	EvUnlock       EventType = "ev_unlock"
)

type Event struct {
	Seq      uint64    `json:"seq"`
	Kind     EventType `json:"type"`
	Game     *Game     `json:"game,omitempty"`
	Target   uint64    `json:"target,omitempty"`
	Col      int       `json:"col,omitempty"`
	Row      int       `json:"row,omitempty"`
	Client   string    `json:"client,omitempty"`
	Amount   int       `json:"amount,omitempty"`
	Team     string    `json:"team,omitempty"`
	Question *Question `json:"question,omitempty"`
	PlayerName string `json:"player_name,omitempty"`
	TeamName string `json:"team_name,omitempty"`
}

// outbound json package
type Outbound struct {
	Seq    uint64            `json:"seq"`
	Event  *Event            `json:"event,omitempty"`
	Role   Role              `json:"role"`
	Assets map[string]string `json:"assets,omitempty"`
	Board  []Cat             `json:"board,omitempty"`
}

// inbound json package
type Inbound struct {
	Id    string
	Event Event `json:"kind"`
	Role  Role
	Out   chan Outbound
}

// the megastruct, this holds all of the program data
type Data struct {
	Config `yaml:"config"`
	Cat    []Cat `yaml:"jeopardy"`
	Client map[string]*Client
	Game   *Game
	In     chan Inbound
	Log    []Event
}

type Config struct {
	Buzzer    string `yaml:"buzzer"`
	Deduction bool   `yaml:"deduction"`
}

// game stuff, gets reset by the reset function, I can't think of a better way to store teams
type Game struct {
	Seq       uint64              `json:"seq"`
	Answered  [][]bool            `json:"answered"`
	LockedOut map[string]struct{} `json:"locked_out"`
	State     State               `json:"state"`
	Buzzer    bool                `json:"buzzer"`
	Team      map[string]*Team    `json:"team"`
	Secret    bool                `json:"show_secret"`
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

func frontend(w http.ResponseWriter, r *http.Request) {
	fe := http.FileServer(http.FS(assets.Frontend))
	c := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	
	if c == "" {
		c = "index.html"
	}
	_, err := assets.Frontend.Open(c)
	switch {
	case os.IsNotExist(err):
		r.URL.Path = "/"
		fe.ServeHTTP(w, r)
	case err == nil:
		fe.ServeHTTP(w,r)
	default:
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}	
}


// initializes the data struct
func newData() *Data {
	d := &Data{
		Client: make(map[string]*Client),
		In:     make(chan Inbound, 64),
		Game: &Game{
			Team:  make(map[string]*Team),
			State: Starting,
		},
	}
	return d
}

func (d *Data) render(id string, o Outbound, ev *Event) {
	o.Event = ev
	select {
	case d.Client[id].Out <- o:
	default:
		<-d.Client[id].Out
		d.Client[id].Out <- o
	}
}

// sends to all clients, seperate funcsto leave the oppurtunity for single client rendering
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
			Event: Event{Kind: EvRegister},
			Id:    id,
			Out:   out,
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
		Event: Event{Kind: EvStateRequest},
		Id:    id,
	}
	d.In <- a

	allowed := []EventType{EvBuzz, EvName, EvNameChange}

	go func() {
		defer cancel()
		var a Inbound
		for {
			err := wsjson.Read(ctx, conn, &a)
			switch {
			case err != nil:
				fmt.Println("read error")
				fmt.Println(err)
				continue
			case a.Event.Kind == EvRegister:
				continue
			case d.Client[id].Role != Admin && !slices.Contains(allowed, a.Event.Kind):
				continue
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

func (d *Data) gameSnap() *Game {

	return &Game{}
}

func (d *Data) step(ev Event) (Event, bool) {
	g := d.Game

	switch ev.Kind {
	case EvStart:
		if g.State != Starting {
			return ev, false
		}

		g.State = Intro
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
		g.LockedOut = make(map[string]struct{})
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
		g.Answered[ev.Col][ev.Row] = true
		g.Team[ev.Team].Score += ev.Amount
		g.State = Reveal

	case EvUnanswered:
		if g.State != Unlock && g.State != GridSelect {
			return ev, false
		}
		g.Answered[ev.Col][ev.Row] = true
		g.State = Reveal
	case EvIncorrect:
		if g.State != Buzzed {
			return ev, false
		}

		if d.Config.Deduction {
			g.Team[ev.Team].Score -= ev.Amount
		}
		g.State = Unlock

	case EvUnlock:
		if g.State != GridSelect {
			return ev, false
		}
		g.State = Unlock

	case EvBuzz:
		if g.State != Unlock {
			return ev, false
		}
		g.LockedOut[ev.Team] = struct{}{}
		g.State = Buzzed
	case EvPass:
		if g.State != GridSelect && g.State != Unlock {
			return ev, false
		}
		g.LockedOut[ev.Team] = struct{}{}
	}

	g.Seq++
	ev.Seq = g.Seq
	ev.Game = d.gameSnap()
	d.Log = append(d.Log, ev)
	return ev, true
}

// backend routes event requests, most get passed to step but a few need custon behavior
func (d *Data) backend() {
	d.Log = append(d.Log, Event{Kind: EvInit, Seq: d.Game.Seq})
	for i := range d.In {
		o := Outbound{}

		ev := i.Event

		switch ev.Kind {
		case EvRegister:
			_, ok := d.Client[i.Id]
			if ok {
				d.Client[i.Id].Role = i.Role
				close(d.Client[i.Id].Out)
				d.Client[i.Id].Out = i.Out
			} else {
				d.Client[i.Id] = &Client{Role: i.Role, Out: i.Out}
			}
		case EvStateRequest:
			ev.Seq = d.Game.Seq
			o.Role = d.Client[i.Id].Role
			o.Board = d.Cat
			d.render(i.Id, o, &ev)
		default:
			ev, ok := d.step(ev)
			if ok {
				d.send(o, ev)
			}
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
	mux.HandleFunc("GET /ws", d.wsHandle)

	mux.HandleFunc("/", frontend)	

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
