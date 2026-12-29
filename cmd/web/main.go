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

//question types
type QuestionType string

// state values
type State int

const (
	Starting State = iota
	Intro
	Unlock
	Buzzed
	Correct
	Incorrect
	Unanswered
	Grid
	Quest
	Final
	Over
)

// transitioning how the game works to an event based system
type EventType string

const (
	EvInit       EventType = "init_screen_shown"
	EvName       EventType = "name_inputted"
	EvNameChange EventType = "player_name_change"
	EvTeamCreate EventType = "team_created"
	EvTeamName   EventType = "team_name_added"
	EvTeamChange EventType = "team_name_changed"
	EvTeamAssign EventType = "player_added_to_team"
	EvStart      EventType = "game_started"

	EvClue       EventType = "grid_space_selected"
	EvUnlock     EventType = "buzzer_unlocked"
	EvBuzz       EventType = "buzzer_pressed"
	EvGrid       EventType = "returned_to_grid"
	EvShowImage  EventType = "image_shown"
	EvCorrect    EventType = "correct_answer"
	EvIncorrect  EventType = "incorrect_answer"
	EvUnanswered EventType = "nobody_got_it_right"
	EvFinal      EventType = "final_jeopardy_initiated"
	EvEnd        EventType = "game_finished"
	EvReset      EventType = "game_restarted"
	EvUndoRuling EventType = "undone_ruling"
	EvUndoBuzzer EventType = "rearmed_buzzer"
)

type Event struct {
	Seq    uint64    `json:"seq"`
	Type   EventType `json:"type"`
	Target uint64 `json:"target,omitempty"`
	Col    int       `json:"col,omitempty"`
	Row    int       `json:"row,omitempty"`
	Client string    `json:"client,omitempty"`
	Amount string `json:"amount,omitempty"`
	State State `json:"state,omitempty"`
	Team string `json:"team,omitempty"`
	Question *Question `json:"question,omitempty"`
}

type Outbound struct {
	Kind  string `json:"kind"`
	Seq   uint64 `json:"seq"`
	Event *Event `json:"event,omitempty"`
	Game  *Game  `json:"game,omitempty"`
}

// inbound json package
type Action struct {
	Headers map[string]string `json:"headers"`
	Id      string            `json:"tab_id"`
	Action  string            `json:"action"`
	Col     int               `json:"q_col"`
	Row     int               `json:"q_row"`
	Amount  int               `json:"amount"`
	Answer  bool              `json:"answer"`
	Player  string            `json:"player"`
	Team    string            `json:"team"`
	Role    string
	Out     chan Outbound
}

// the megastruct, this holds all of the program data
type Data struct {
	Config `yaml:"config"`
	Cat []Cat `yaml:"jeopardy"`
	Client map[string]*Client
	Game   *Game
	In     chan Action
	html   *htmlRenderer
	Log    []Event
}

type Config struct {
	Buzzer string `yaml:"buzzer"`

}

// game stuff, gets reset by the reset function, I can't think of a better way to store teams
type Game struct {
	Seq uint64 `json:"seq"`
	Answered [][]int `json:"answered"`
	State  State `json:"state"`
	Buzzer bool `json:"buzzer"`
	Team   map[string]*Team `json:"team"`
}

type Team struct {
	Name   string `json:"name"`
	Score  int `json:"score"`
	Member []string `json:"member"`
}

type Client struct {
	Out  chan Outbound
	Name string
	Role string
	Team string
}

type Cat struct {
	Secret bool `yaml:"secret"`
	Type string `yaml:"type"`
	Name      string     `yaml:"name"`
	Questions []Question `yaml:"questions"`
}

type Question struct {
	Type string `yaml:"type"`
	Amount   int    `yaml:"amount"`
	Question string `yaml:"question"`
	Answer   string `yaml:"answer"`
	Image    Image `yaml:"image"`
}

type Image struct {
	Clue string `yaml:"clue"`
	Reveal string `yaml:"reveal"`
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
		In:     make(chan Action, 64),
		html:   h,
		Game: &Game{
			Team: make(map[string]*Team),
		},
	}
	return d
}

// in game rendering function, I'm still figuring this one out
func (d *Data) render(id string) {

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

func (d *Data) player(w http.ResponseWriter, r *http.Request) {

}

// websocket handler, it makes sure the client connecting has a uuid, assigns the client an outbound channel, then concurrently reads from and writes to the websocket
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

	switch {
	case q.Has("role"):
		a := Action{
			Action: "register",
			Role:   q.Get("role"),
			Id:     id,
			Out:    out,
		}

		d.In <- a
	default:
		conn.Close(websocket.StatusPolicyViolation, "no role")
		return
	}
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

func (d *Data) step(ev Event) (Event, bool){
	g := d.Game

	switch ev.Type {
		
	}
	
	g.Seq++
	ev.Seq = g.Seq
	d.Log = append(d.Log, ev)
	return ev, true
}

// the megaswitch, the entire game lives here
func (d *Data) backend() {
	for i := range d.In {
		switch i.Action {
		case "register":
			_, ok := d.Client[i.Id]
			switch {
			case ok:
				d.Client[i.Id].Role = i.Role
				close(d.Client[i.Id].Out)
				d.Client[i.Id].Out = i.Out
			case i.Role == "admin":
				d.Client[i.Id] = &Client{Out: i.Out, Role: "admin"}
			case i.Role == "game":
				d.Client[i.Id] = &Client{Out: i.Out, Role: "game"}
			case i.Role == "player":
				d.Client[i.Id] = &Client{Out: i.Out, Role: "player"}
			default:
				fmt.Println("role not recognized")
				close(i.Out)
			}
		case "starting":

		case "show-grid":

		case "grid-select":
			
		case "return-to-grid":
			
		case "unlock-buzzer":

		case "player":

		case "buzzer":

		case "add-team":

		case "add-to-team":

		case "answer":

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
