// Package obs serializes OBS WebSocket v5 requests. Failed calls are never
// replayed automatically: a lost StartRecord response may still mean success.
package obs

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/andreykaipov/goobs"
	obsconfig "github.com/andreykaipov/goobs/api/requests/config"
)

type Client struct {
	Address, Password string
	mu                sync.Mutex
	conn              *goobs.Client
}

type Status struct {
	Connected bool   `json:"connected"`
	Recording bool   `json:"recording"`
	Paused    bool   `json:"paused"`
	Error     string `json:"error,omitempty"`
}

func (c *Client) call(fn func(*goobs.Client) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		conn, err := goobs.New(c.Address, goobs.WithPassword(c.Password), goobs.WithEventSubscriptions(0),
			goobs.WithResponseTimeoutDuration(5*time.Second), goobs.WithWriteTimeoutDuration(5*time.Second))
		if err != nil {
			// 認証メッセージを含む可能性があるため接続エラーをそのまま公開しない。
			return errors.New("OBS に接続できません。起動・ポート・認証を確認してください")
		}
		c.conn = conn
	}
	if err := fn(c.conn); err != nil {
		c.conn.Disconnect()
		c.conn = nil
		return fmt.Errorf("OBS: %w", err)
	}
	return nil
}

func (c *Client) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		c.conn.Disconnect()
		c.conn = nil
	}
}

func (c *Client) Status() (s Status) {
	err := c.call(func(conn *goobs.Client) error {
		r, err := conn.Record.GetRecordStatus()
		if err == nil {
			s = Status{Connected: true, Recording: r.OutputActive, Paused: r.OutputPaused}
		}
		return err
	})
	if err != nil {
		s.Error = err.Error()
	}
	return s
}

func (c *Client) Preflight() (string, error) {
	var dir string
	err := c.call(func(conn *goobs.Client) error {
		v, err := conn.General.GetVersion()
		if err != nil {
			return err
		}
		for _, name := range []string{"GetRecordStatus", "GetRecordDirectory", "SetRecordDirectory", "StartRecord", "StopRecord"} {
			if !slices.Contains(v.AvailableRequests, name) {
				return fmt.Errorf("%s に対応していません", name)
			}
		}
		r, err := conn.Record.GetRecordStatus()
		if err != nil {
			return err
		}
		if r.OutputActive {
			return errors.New("すでに録画中です")
		}
		d, err := conn.Config.GetRecordDirectory()
		if err != nil {
			return err
		}
		dir = d.RecordDirectory
		if dir == "" {
			return errors.New("元の録画保存先が空です")
		}
		return nil
	})
	return dir, err
}

func (c *Client) SetDirectory(dir string) error {
	return c.call(func(conn *goobs.Client) error {
		_, err := conn.Config.SetRecordDirectory(obsconfig.NewSetRecordDirectoryParams().WithRecordDirectory(dir))
		if err != nil {
			return err
		}
		r, err := conn.Config.GetRecordDirectory()
		if err != nil {
			return err
		}
		if r.RecordDirectory == dir {
			return nil
		}
		// Windows では区切り文字や大文字小文字の表記が異なる場合がある。
		want, err := os.Stat(dir)
		if err != nil {
			return err
		}
		got, err := os.Stat(r.RecordDirectory)
		if err != nil || !os.SameFile(want, got) {
			return errors.New("録画保存先が指定と異なります")
		}
		return nil
	})
}

func (c *Client) Start() error {
	return c.call(func(conn *goobs.Client) error {
		_, err := conn.Record.StartRecord()
		return err
	})
}

func (c *Client) Stop() (string, error) {
	var path string
	err := c.call(func(conn *goobs.Client) error {
		r, err := conn.Record.StopRecord()
		if err == nil {
			path = r.OutputPath
		}
		return err
	})
	return path, err
}
