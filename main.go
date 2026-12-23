package main

import (
	"net/http"
	"github.com/goccy/go-yaml"
	"os"
)

type Config struct {
	Category []Cat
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

	http.HandleFunc("/player", c.player)
	http.HandleFunc("/", c.game)
	http.HandleFunc("/admin", c.admin)

	go http.ListenAndServe(":8080", nil)

	c.backend()
}

