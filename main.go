package main

import (
	"net/http"
	"github.com/goccy/go-yaml"
	"github.com/coder/websocket"
	"os"
	"sync"
)

type Config struct {
	Category []Cat
	Mu sync.RWMutex
	Name string
	Clients map[*websocket.Conn]struct{}
}

type Cat struct {
	Name string `yaml:"name"`
	Question []Question
}

type Question struct {
	Amount int `yaml:"amount"`
	Question string `yaml:"question"`
	Answer string `yaml:"answer"`
	Image string `yaml:"image"`
	Answered bool
}

func newConn() *Config {
	return &Config{
		Clients: make(map[*websocket.Conn]struct{}),
	}
}

func (c *Config) game(w http.ResponseWriter, r *http.Request) {

}

func (c *Config) admin(w http.ResponseWriter, r *http.Request) {

}

func (c *Config) player(w http.ResponseWriter, r *http.Request) {

}

func (c *Config) backend(){
		
}

func main() {
	var c Config
	f, err := os.ReadFile("config.yaml")
	if err != nil {
		panic(err)
	}
	err = yaml.Unmarshal(f, &c)
	if err != nil {
		panic(err)
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/player", c.player)
	mux.HandleFunc("/", c.game)
	mux.HandleFunc("/admin", c.admin)

	go http.ListenAndServe(":8080", nil)

	c.backend()
}

