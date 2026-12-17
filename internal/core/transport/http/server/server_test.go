package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestServeDrainsAnActiveRequest(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	active := make(chan struct{})
	finish := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-finish:
		default:
			close(finish)
		}
	})
	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			close(active)
			<-finish
			w.WriteHeader(http.StatusNoContent)
		}),
	}
	serverDone := make(chan error, 1)
	go func() {
		serverDone <- Serve(ctx, server, listener)
	}()

	client := &http.Client{Timeout: 5 * time.Second}
	result := make(chan struct {
		status int
		err    error
	}, 1)
	go func() {
		response, err := client.Get("http://" + listener.Addr().String())
		status := 0
		if err == nil {
			status = response.StatusCode
			_, err = io.Copy(io.Discard, response.Body)
			if closeErr := response.Body.Close(); err == nil {
				err = closeErr
			}
		}
		result <- struct {
			status int
			err    error
		}{status, err}
	}()
	select {
	case <-active:
	case <-time.After(5 * time.Second):
		t.Fatal("server did not receive the test request")
	}

	stop()
	deadline := time.Now().Add(5 * time.Second)
	for {
		connection, err := net.DialTimeout("tcp", listener.Addr().String(), time.Second)
		if err != nil {
			break
		}
		if err := connection.Close(); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatal("server continued to accept connections after shutdown")
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-serverDone:
		t.Fatal("server stopped while the active request was still pending")
	default:
	}
	close(finish)

	select {
	case response := <-result:
		if response.err != nil || response.status != http.StatusNoContent {
			t.Fatalf("active request failed during shutdown: status %d, error %v", response.status, response.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("active request did not complete")
	}
	select {
	case err := <-serverDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down after the active request completed")
	}
}
