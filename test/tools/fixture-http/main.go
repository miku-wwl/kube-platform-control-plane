// Command fixture-http serves a sealed, test-only bare Git fixture.
package main

import (
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "check-denied-egress" {
		// TEST-NET-1 is reserved for documentation and never points at AWS.
		conn, err := net.DialTimeout("tcp4", "192.0.2.1:443", 3*time.Second)
		if err == nil {
			_ = conn.Close()
			log.Fatal("the default-deny probe unexpectedly reached its destination")
		}
		log.Print("external test route denied")
		return
	}
	server := &http.Server{
		Addr:              ":8080",
		Handler:           http.FileServer(http.Dir("/srv")),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      15 * time.Second,
	}
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
