package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
)

type Server struct {
	handler *Handler
	mu      sync.RWMutex
	running bool
}

func NewServer(handler *Handler) *Server {
	return &Server{handler: handler}
}

func (s *Server) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return fmt.Errorf("server already running")
	}
	s.running = true
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	return s.Serve(ctx, os.Stdin, os.Stdout)
}

type readResult struct {
	line []byte
	err  error
}

func readLines(r io.Reader) <-chan readResult {
	reader := bufio.NewReader(r)
	lineChan := make(chan readResult, 1)
	go func() {
		for {
			line, err := reader.ReadBytes('\n')
			lineChan <- readResult{line: line, err: err}
			if err != nil {
				return
			}
		}
	}()
	return lineChan
}

func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	writer := bufio.NewWriter(out)
	lineChan := readLines(in)

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("server stopped: %w", ctx.Err())
		case result := <-lineChan:
			if errors.Is(result.err, io.EOF) {
				return nil
			}
			if result.err != nil {
				return fmt.Errorf("read error: %w", result.err)
			}
			if err := s.handleLine(ctx, writer, result.line); err != nil {
				return err
			}
		}
	}
}

func (s *Server) handleLine(ctx context.Context, w *bufio.Writer, line []byte) error {
	if len(line) == 0 {
		return nil
	}

	var req Request
	if err := json.Unmarshal(line, &req); err != nil {
		return writeResponse(w, &Response{
			JSONRPC: "2.0",
			Error:   NewError(ErrorParseError, "Parse error"),
			ID:      nil,
		})
	}

	resp := s.handler.Handle(ctx, &req)
	if resp == nil {
		return nil
	}
	return writeResponse(w, resp)
}

func writeResponse(w *bufio.Writer, resp *Response) error {
	data, err := json.Marshal(resp)
	if err != nil {
		return fmt.Errorf("encoding response: %w", err)
	}
	data = append(data, '\n')
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("writing response: %w", err)
	}
	if err := w.Flush(); err != nil {
		return fmt.Errorf("flushing response: %w", err)
	}
	return nil
}
