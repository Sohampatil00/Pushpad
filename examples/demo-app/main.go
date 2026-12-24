package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	http.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintln(w, "Hello from a Pushpad deployment")
	})
	log.Printf("demo app listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}
