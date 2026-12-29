package workspace

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	maxLogStreams     = 8
	maxLogStreamLines = 5000
	maxLogStreamBytes = 4 * 1024 * 1024
	maxLogLineBytes   = 64 * 1024
)

type logEntry struct {
	seq  uint64
	line string
}

type LogStreamChunk struct {
	Lines   []string `json:"lines"`
	NextSeq uint64   `json:"nextSeq"`
	Dropped uint64   `json:"dropped"`
	Closed  bool     `json:"closed"`
	Error   string   `json:"error"`
}

type logStream struct {
	hostID  string
	client  *ssh.Client
	session *ssh.Session
	once    sync.Once

	mu        sync.Mutex
	entries   []logEntry
	bytesUsed int
	nextSeq   uint64
	dropped   uint64
	closed    bool
	errMsg    string
}

func (ls *logStream) close() {
	ls.once.Do(func() {
		if ls.session != nil {
			_ = ls.session.Signal(ssh.SIGTERM)
			_ = ls.session.Close()
		}
		if ls.client != nil {
			_ = ls.client.Close()
		}
	})
}

func (ls *logStream) appendLine(line string) {
	if len(line) > maxLogLineBytes {
		line = truncateUTF8(line, maxLogLineBytes) + " …[truncated]"
	}
	ls.mu.Lock()
	defer ls.mu.Unlock()
	ls.nextSeq++
	ls.entries = append(ls.entries, logEntry{seq: ls.nextSeq, line: line})
	ls.bytesUsed += len(line)
	for len(ls.entries) > maxLogStreamLines || ls.bytesUsed > maxLogStreamBytes {
		ls.bytesUsed -= len(ls.entries[0].line)
		ls.entries = ls.entries[1:]
		ls.dropped++
	}
}

func (ls *logStream) readAfter(afterSeq uint64) LogStreamChunk {
	ls.mu.Lock()
	defer ls.mu.Unlock()

	out := LogStreamChunk{
		Lines:   []string{},
		NextSeq: afterSeq,
		Closed:  ls.closed,
		Error:   ls.errMsg,
	}
	if len(ls.entries) > 0 {
		earliest := ls.entries[0].seq
		if afterSeq+1 < earliest {
			out.Dropped = (earliest - 1) - afterSeq
		}
		for _, entry := range ls.entries {
			if entry.seq > afterSeq {
				out.Lines = append(out.Lines, entry.line)
				out.NextSeq = entry.seq
			}
		}
	} else if ls.nextSeq > afterSeq {
		out.Dropped = ls.nextSeq - afterSeq
		out.NextSeq = ls.nextSeq
	}
	return out
}

func (s *Service) OpenLogStream(id, secret, target string, tail int) (string, error) {
	if !containerID.MatchString(target) {
		return "", errors.New("invalid container ID")
	}
	if tail < 0 {
		tail = 200
	}
	if tail > 2000 {
		tail = 2000
	}
	h, err := s.host(id)
	if err != nil {
		return "", err
	}

	s.logStreamsMu.Lock()
	if s.logStreamsClosing || len(s.logStreams) >= maxLogStreams {
		s.logStreamsMu.Unlock()
		return "", errors.New("log stream limit reached or app closing")
	}
	s.logStreamsMu.Unlock()

	c, err := connect(h, secret)
	if err != nil {
		return "", err
	}
	timer := time.AfterFunc(15*time.Second, func() { _ = c.Close() })
	session, err := c.NewSession()
	if err != nil {
		timer.Stop()
		_ = c.Close()
		return "", err
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		timer.Stop()
		_ = session.Close()
		_ = c.Close()
		return "", err
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		timer.Stop()
		_ = session.Close()
		_ = c.Close()
		return "", err
	}

	cmd := fmt.Sprintf("docker logs -f --timestamps --tail %d %s", tail, target)
	if err = session.Start(cmd); err != nil {
		timer.Stop()
		_ = session.Close()
		_ = c.Close()
		return "", err
	}
	timer.Stop()

	var raw [16]byte
	if _, err = rand.Read(raw[:]); err != nil {
		_ = session.Close()
		_ = c.Close()
		return "", err
	}
	streamID := hex.EncodeToString(raw[:])

	ls := &logStream{hostID: id, client: c, session: session}
	s.logStreamsMu.Lock()
	if s.logStreamsClosing || len(s.logStreams) >= maxLogStreams {
		s.logStreamsMu.Unlock()
		ls.close()
		return "", errors.New("log stream limit reached or app closing")
	}
	s.logStreams[streamID] = ls
	s.logStreamsMu.Unlock()

	var wg sync.WaitGroup
	readPipe := func(r io.Reader) {
		defer wg.Done()
		reader := bufio.NewReaderSize(r, 16*1024)
		for {
			line, readErr := reader.ReadString('\n')
			if len(line) > 0 {
				ls.appendLine(strings.TrimRight(line, "\r\n"))
			}
			if readErr != nil {
				return
			}
		}
	}
	wg.Add(2)
	go readPipe(stdout)
	go readPipe(stderr)
	go func() {
		wg.Wait()
		waitErr := session.Wait()
		ls.mu.Lock()
		ls.closed = true
		if waitErr != nil && ls.errMsg == "" {
			ls.errMsg = waitErr.Error()
		}
		ls.mu.Unlock()
		ls.close()
	}()
	return streamID, nil
}

func (s *Service) ReadLogStream(streamID string, afterSeq uint64) (LogStreamChunk, error) {
	s.logStreamsMu.Lock()
	ls := s.logStreams[streamID]
	s.logStreamsMu.Unlock()
	if ls == nil {
		return LogStreamChunk{}, errors.New("log stream not found")
	}
	chunk := ls.readAfter(afterSeq)
	return chunk, nil
}

func (s *Service) CloseLogStream(streamID string) {
	s.logStreamsMu.Lock()
	ls := s.logStreams[streamID]
	delete(s.logStreams, streamID)
	s.logStreamsMu.Unlock()
	if ls != nil {
		ls.close()
	}
}

func (s *Service) stopHostLogStreams(hostID string) {
	s.logStreamsMu.Lock()
	var victims []*logStream
	for id, ls := range s.logStreams {
		if ls.hostID == hostID {
			victims = append(victims, ls)
			delete(s.logStreams, id)
		}
	}
	s.logStreamsMu.Unlock()
	for _, ls := range victims {
		ls.close()
	}
}

func (s *Service) closeLogStreams() {
	s.logStreamsMu.Lock()
	s.logStreamsClosing = true
	victims := make([]*logStream, 0, len(s.logStreams))
	for id, ls := range s.logStreams {
		victims = append(victims, ls)
		delete(s.logStreams, id)
	}
	s.logStreamsMu.Unlock()
	for _, ls := range victims {
		ls.close()
	}
}
