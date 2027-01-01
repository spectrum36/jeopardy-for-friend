package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/goccy/go-yaml"
	"github.com/google/uuid"
	"jeopardy/assets"
	"net"
	"net/http"
	"os"
	"slices"
)

//TODO: custom type validation, custom question type events, admin authorization, fishing minigame

// role types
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
	Answered   State = "answered"
	NoChange   State = ""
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
	EvBuzz         EventType = "ev_buzz"
	EvCorrect      EventType = "ev_correct"
	EvEnd          EventType = "ev_end"
	EvFinal        EventType = "ev_final"
	EvGridReturn   EventType = "ev_grid_refurn"
	EvGridSelect   EventType = "ev_grid_select"
	EvGridShow     EventType = "ev_grid_show"
	EvHideSecret   EventType = "ev_hide_secret"
	EvIncorrect    EventType = "ev_incorrect"
	EvInit         EventType = "ev_init" //server intialization event
	EvIntroDone    EventType = "ev_intro_done"
	EvNameChange   EventType = "ev_name_change"
	EvNextCat      EventType = "ev_next_cat"
	EvPass         EventType = "ev_pass"
	EvRegister     EventType = "ev_register" //untracked server event for inital ws handshake
	EvReset        EventType = "ev_reset"
	EvShowImage    EventType = "ev_show_image"
	EvShowAnswer   EventType = "show_answer"
	EvShowSecret   EventType = "ev_show_secret"
	EvStart        EventType = "ev_start"
	EvStateRequest EventType = "ev_state_request" //untracked client event to get most recent gamestate
	EvTeamAssign   EventType = "ev_team_assign"
	EvTeamChange   EventType = "ev_team_change"
	EvTeamCreate   EventType = "ev_team_create"
	EvUnanswered   EventType = "ev_unanswered"
	EvUndo         EventType = "ev_undo"
	EvUnlock       EventType = "ev_unlock"
)

var AllowedStates = map[EventType]Transition{
	EvBuzz:       {From: []State{Unlock}, To: Buzzed},
	EvCorrect:    {From: []State{Buzzed}, To: Answered},
	EvEnd:        {From: []State{Final}, To: Over},
	EvFinal:      {From: []State{GridReturn}, To: Final},
	EvGridReturn: {From: []State{Unlock, GridSelect, Reveal}, To: GridReturn},
	EvGridSelect: {From: []State{GridShow, GridReturn}, To: GridSelect},
	EvGridShow:   {From: []State{Intro}, To: GridShow},
	EvHideSecret: {From: []State{GridReturn}, To: NoChange},
	EvIncorrect:  {From: []State{Buzzed}, To: Reveal}, //check up on this
	EvNameChange: {From: []State{Starting}, To: NoChange},
	EvNextCat:    {From: []State{Intro}, To: NoChange},
	EvPass:       {From: []State{Unlock, Buzzed, GridSelect}, To: NoChange},
	EvShowAnswer: {From: []State{Answered}, To: Reveal},
	EvShowImage:  {From: []State{Reveal, GridSelect}, To: NoChange},
	EvShowSecret: {From: []State{GridReturn}, To: NoChange},
	EvStart:      {From: []State{Starting}, To: Intro},
	EvTeamAssign: {From: []State{Starting}, To: NoChange},
	EvTeamChange: {From: []State{Starting}, To: NoChange},
	EvTeamCreate: {From: []State{Starting}, To: NoChange},
	EvUnanswered: {From: []State{GridSelect, Unlock}, To: Answered},
	EvUndo:      {From: []State{}, To: NoChange},
	EvUnlock:     {From: []State{GridSelect}, To: Unlock},
}

type Transition struct {
	From []State
	To   State
}

type Event struct {
	Seq        uint32    `json:"seq"`
	Kind       EventType `json:"type"`
	Game       *Game     `json:"game,omitempty"`
	Target     uint32    `json:"target,omitempty"`
	Col        int       `json:"col,omitempty"`
	Row        int       `json:"row,omitempty"`
	Amount     int       `json:"amount,omitempty"`
	PlayerName string    `json:"player_name,omitempty"`
	PlayerId   string    `json:"player_id,omitempty"`
	TeamName   string    `json:"team_name,omitempty"`
	TeamId     string    `json:"team_id,omitempty"`
}

// outbound json package
type Outbound struct {
	Event  *Event            `json:"event,omitempty"`
	Role   Role              `json:"role"`
	Assets map[string]string `json:"assets,omitempty"`
	Board  []Cat             `json:"board,omitempty"`
}

// inbound json package
type Inbound struct {
	Id    string `json:"uuid"`
	Event Event  `json:"kind"`
	Role  Role
	Out   chan Outbound
}

// the megastruct, this holds all of the program data
type Data struct {
	Seq    uint32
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
	Answered  [][]bool              `json:"answered"`
	LockedOut map[string]struct{}   `json:"locked_out,omitempty"`
	State     State                 `json:"state"`
	Team      map[string]*Team      `json:"team,omitempty"`
	Secret    bool                  `json:"show_secret"`
	Player   map[string]*User     `json:"players,omitempty"`
}

//game information abour the client, meant to be reset
type User struct {
	Name string `json:"name"`
	Team string `json:"team"`
	BuzzCount *BuzzCount `json:"buzz_count"`
}

type BuzzCount struct {
	Allowed   int `json:"allowed"`
	Unallowed int `json:"unallowed"`
}

type Team struct {
	Name   string   `json:"name"`
	Score  int      `json:"score"`
	Member []string   `json:"member"`
}

//server information about the client
type Client struct {
	Out  chan Outbound
	Role Role
}

type Cat struct {
	Secret    bool        `yaml:"secret"`
	Name      string      `yaml:"name"`
	Question []*Question `yaml:"questions"`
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
	allowed := []string{string(Display), string(Admin), string(Player)}
	role := r.PathValue("role")

	if !slices.Contains(allowed, role) {
		http.Error(w, "page not found", http.StatusNotFound)
		return
	}
	c := "/" + role

	_, err := r.Cookie("client_id")
	if err != nil {
		if errors.Is(err, http.ErrNoCookie) {
			id := uuid.NewString()
			http.SetCookie(w, &http.Cookie{
				Name:     "client_id",
				Value:    id,
				Path:     c,
				MaxAge:   60 * 60 * 24 * 365,
				HttpOnly: false,
				SameSite: http.SameSiteLaxMode,
			})
		} else {
			http.Error(w, "Bad request", http.StatusBadRequest)
			return
		}
	}

	fe := http.FileServer(http.FS(assets.Frontend))
	_, err = assets.Frontend.Open("index.html")
	switch err {
	case nil:
		fe.ServeHTTP(w, r)
	default:
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}
}
func (d *Data) newAnswered() [][]bool {
	a := make([][]bool, len(d.Cat))
	for i := range a {
		a[i] = make([]bool, len(d.Cat[i].Question))
	}

	return a
}

//initializes game struct, seperate func for easy resets
func (d *Data) newGame() *Game {
	return &Game{
		Team:      make(map[string]*Team),
		LockedOut: make(map[string]struct{}),
		Player:   make(map[string]*User),
		State:     Starting,
		Answered: d.newAnswered(),
	}
}

// initializes the data struct
func newData() *Data {
	d := &Data{
		Client: make(map[string]*Client),
		In:     make(chan Inbound, 64),
	}
	
	f, err := os.ReadFile("configs/questions.yaml")
	if err != nil {
		panic(err)
	}
	err = yaml.Unmarshal(f, d)
	if err != nil {
		panic(err)
	}
	
	d.Game = d.newGame()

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
	for id := range d.Client {
		d.render(id, o, &ev)
	}
}

// websocket handler, it makes sure the client connecting has a uuid, assigns the client an outbound channel, then concurrently reads from and writes to the websocket
func (d *Data) wsHandle(w http.ResponseWriter, r *http.Request) {
	fmt.Println("websocket connection attempted")

	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		fmt.Printf("accept error: %v", err)
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "fuck outta here")

	cookie, err := r.Cookie("client_id")
	if err != nil {
		fmt.Println("client cookie error")
		fmt.Println(err)
		return
	}

	id := cookie.Value

	out := make(chan Outbound, 16)
	a := Inbound{
		Event: Event{Kind: EvRegister},
		Id:    id,
		Out:   out,
	}

	role := r.PathValue("role")
	var rl Role

	switch role {
	case "admin":
		a.Role = Admin
		rl = Admin
	case "display":
		a.Role = Display
		rl = Display	
	case "player":
		a.Role = Player
		rl = Player
	default:
		fmt.Println("malformed role")
		err := conn.Close(websocket.StatusPolicyViolation, "malformed role")
		close(out)
		if err != nil {
			fmt.Println(err)
			return
		}
		return
	}

	d.In <- a
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	a = Inbound{
		Event: Event{Kind: EvStateRequest},
		Id:    id,
	}
	d.In <- a

	allowed := []EventType{EvBuzz, EvNameChange, EvPass}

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
			case rl != Admin && !slices.Contains(allowed, a.Event.Kind):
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
	g := &Game{
		State: d.Game.State,
		Secret: d.Game.Secret,
	}

	if d.Game.Answered != nil {
		g.Answered = make([][]bool, len(d.Game.Answered))
		for i := range d.Game.Answered  {
			g.Answered[i] = make([]bool, len(d.Game.Answered[i]))
			copy(g.Answered[i], d.Game.Answered[i])
		}
	}

	if d.Game.Team != nil {
		g.Team = make(map[string]*Team)
		for k, v := range d.Game.Team {
			g.Team[k] = &Team{
				Name: v.Name,
				Score: v.Score,
			}
			
			if v.Member != nil {
				g.Team[k].Member = make([]string, len(v.Member))
				copy(g.Team[k].Member, v.Member)
			}
		}

		if d.Game.LockedOut != nil {
			g.LockedOut = make(map[string]struct{})
			for k, v := range d.Game.LockedOut {
				g.LockedOut[k] = v
			}
		}
	}

	if d.Game.Player != nil {
		g.Player = make(map[string]*User)
		for k, v := range d.Game.Player {
			g.Player[k] = &User{
				Name: v.Name,
				Team: v.Team,
				BuzzCount: &BuzzCount{
					Allowed: v.BuzzCount.Allowed,
					Unallowed: v.BuzzCount.Unallowed,
				},
			}
		}
	}

	return g
}

func (d *Data) step(ev Event, a Inbound) (Event, bool) {
	g := d.Game

	if !slices.Contains(AllowedStates[ev.Kind].From, g.State) || len(AllowedStates[ev.Kind].From) == 0 {
		if ev.Kind == EvBuzz {
			g.Player[a.Id].BuzzCount.Unallowed += 1
		}
		return ev, false
	}
	switch ev.Kind {
	case EvBuzz:
		_, ok := g.LockedOut[ev.TeamId]
		if ok {
			g.Player[a.Id].BuzzCount.Unallowed += 1
			return ev, false
		}
		g.Player[a.Id].BuzzCount.Allowed += 1

		g.LockedOut[ev.TeamId] = struct{}{}
	case EvCorrect:
		g.Answered[ev.Col][ev.Row] = true
		g.Team[ev.TeamId].Score += ev.Amount

	case EvGridReturn:
		g.LockedOut = make(map[string]struct{})

	case EvHideSecret:
		g.Secret = false
	case EvIncorrect:
		if d.Config.Deduction {
			g.Team[ev.TeamId].Score -= ev.Amount
		}
	case EvNameChange:
		_, ok := g.Player[a.Id]
		if ok {
			g.Player[a.Id].Name = ev.PlayerName 
		} else {
			g.Player[a.Id] = &User{Name: ev.PlayerName, BuzzCount: &BuzzCount{}}
		}

	case EvNextCat:

	case EvPass:
		g.LockedOut[ev.TeamId] = struct{}{}

	case EvReset:
		d.Game = d.newGame()
		g = d.Game

	case EvShowSecret:
		g.Secret = true

	case EvTeamAssign:
		g.Team[ev.TeamId].Member = append(g.Team[ev.TeamId].Member, ev.PlayerId)

	case EvTeamChange:
		g.Team[ev.TeamId].Name = ev.TeamName

	case EvTeamCreate:
		id := uuid.NewString()
		g.Team[id] = &Team{}

	case EvUnanswered:
		g.Answered[ev.Col][ev.Row] = true

	case EvUndo:
		d.Game = d.Log[len(d.Log)-2].Game
		g = d.Game

	}

	s := AllowedStates[ev.Kind].To
	if s != NoChange {
		g.State = s
	}
	d.Seq++
	ev.Seq = d.Seq
	ev.Game = d.gameSnap()
	d.Log = append(d.Log, ev)
	return ev, true
}

// backend routes event requests, most jusr get passed to step and send, but a few need custon behavior
func (d *Data) backend() {
	d.Log = append(d.Log, Event{Kind: EvInit, Seq: d.Seq, Game: d.gameSnap()})
	for a := range d.In {
		o := Outbound{}

		ev := a.Event

		switch ev.Kind {
		case EvRegister:
			_, ok := d.Client[a.Id]
			if ok {
				d.Client[a.Id].Role = a.Role
				close(d.Client[a.Id].Out)
				d.Client[a.Id].Out = a.Out
			} else {
				d.Client[a.Id] = &Client{Role: a.Role, Out: a.Out}
			}
		case EvStateRequest:
			ev.Seq = d.Seq
			o.Board = d.Cat
			ev.Game = d.Game
			d.render(a.Id, o, &ev)
		case EvNameChange:
			ev, ok := d.step(ev, a)
			if ok {
				for i, c := range d.Client {
					if c.Role == Display || c.Role == Admin {
						d.render(i, o, &ev)
					}
				}
				d.render(a.Id, o, &ev)
			}
		case EvTeamCreate:
			ev, ok := d.step(ev, a)
			if ok {
				for i, c := range d.Client {
					if c.Role == Admin {
						d.render(i, o, &ev)
					}
				}
			}
		case EvTeamAssign:
			ev, ok := d.step(ev, a)
			if ok {
				for i, c := range d.Client {
					if c.Role == Admin {
						d.render(i, o, &ev)
					}
				}
			}
		case EvTeamChange:
			ev, ok := d.step(ev, a)
			if ok {
				for i, c := range d.Client {
					if c.Role == Admin {
						d.render(i, o, &ev)
					}
				}
			}
		default:
			ev, ok := d.step(ev, a)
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

	mux.Handle("GET /static/{dir}/", http.StripPrefix("/static", fs))
	mux.HandleFunc("/{role}/ws", d.wsHandle)

	mux.HandleFunc("/{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/player", http.StatusFound)
	})
	mux.HandleFunc("/{role}", frontend)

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
