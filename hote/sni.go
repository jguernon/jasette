package main

// The apps' door (:47800): each TLS connection is read up to its ClientHello,
// its SNI (bob1234-srv.jasette.net) names the server, and the connection goes
// there untouched (the ClientHello included): the TLS session is between the
// app and that person's jasette-serveur, with its own certificate and
// fingerprint, as at home. An unknown name: closed at once.

import (
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

var errLu = errors.New("ClientHello lu")

// lecteurSeul: a connection that only reads, keeping what it read.
type lecteurSeul struct {
	r   io.Reader
	lus bytes.Buffer
}

func (c *lecteurSeul) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.lus.Write(p[:n])
	return n, err
}
func (*lecteurSeul) Write([]byte) (int, error)        { return 0, io.ErrClosedPipe }
func (*lecteurSeul) Close() error                     { return nil }
func (*lecteurSeul) LocalAddr() net.Addr              { return nil }
func (*lecteurSeul) RemoteAddr() net.Addr             { return nil }
func (*lecteurSeul) SetDeadline(time.Time) error      { return nil }
func (*lecteurSeul) SetReadDeadline(time.Time) error  { return nil }
func (*lecteurSeul) SetWriteDeadline(time.Time) error { return nil }

// lireSNI: the ClientHello's server name, and the bytes read.
func lireSNI(c net.Conn) (string, []byte, error) {
	l := &lecteurSeul{r: io.LimitReader(c, 16384)}
	var nom string
	err := tls.Server(l, &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		nom = h.ServerName
		return nil, errLu
	}}).Handshake()
	if nom == "" {
		if err == nil {
			err = errors.New("sans SNI")
		}
		return "", nil, err
	}
	return strings.ToLower(nom), l.lus.Bytes(), nil
}

func (h *Hote) aiguiller(adresse string) error {
	ln, err := net.Listen("tcp", adresse)
	if err != nil {
		return err
	}
	go func() {
		<-h.ctx.Done()
		ln.Close()
	}()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				if h.ctx.Err() != nil {
					return
				}
				time.Sleep(100 * time.Millisecond)
				continue
			}
			go h.relayer(c)
		}
	}()
	return nil
}

func (h *Hote) relayer(c net.Conn) {
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	nom, debut, err := lireSNI(c)
	if err != nil {
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	court, ok := strings.CutSuffix(nom, suffixe+"."+h.domaine)
	h.mu.Lock()
	s := h.serveurs[court]
	h.mu.Unlock()
	if !ok || s == nil {
		return
	}
	d, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", s.Port), 5*time.Second)
	if err != nil {
		return
	}
	defer d.Close()
	if _, err := d.Write(debut); err != nil {
		return
	}
	var g sync.WaitGroup
	g.Add(2)
	copier := func(dst, src net.Conn) {
		defer g.Done()
		_, _ = io.Copy(dst, src)
		if t, ok := dst.(*net.TCPConn); ok {
			_ = t.CloseWrite()
		}
	}
	go copier(d, c)
	go copier(c, d)
	g.Wait()
}
