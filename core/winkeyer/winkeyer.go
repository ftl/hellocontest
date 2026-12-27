package winkeyer

import (
	"errors"

	wk "github.com/ftl/wk-go"

	"github.com/ftl/hellocontest/core/model"
)

type keyer interface {
	Open(automaticReconnect bool) (bool, error)
	Close() error
	IsOpen() bool
	Speed(wpm int) error
	Send(text string) error
	Abort() error
	Notify(listener any)
}

type Client struct {
	keyer       keyer
	asyncRunner model.AsyncRunner
	listeners   []any
	opened      chan struct{}
}

func NewClient(address string, asyncRunner model.AsyncRunner) (*Client, error) {
	if address == "" {
		return nil, errors.New("the serial port of the WinKeyer is missing")
	}
	return newClient(wk.NewKeyer(address), asyncRunner), nil
}

func newClient(keyer keyer, asyncRunner model.AsyncRunner) *Client {
	result := &Client{
		keyer:       keyer,
		asyncRunner: asyncRunner,
		opened:      make(chan struct{}),
	}
	keyer.Notify(result)
	go func() {
		defer close(result.opened)
		// with automatic reconnect, Open does not fail for a missing device
		keyer.Open(true)
	}()
	return result
}

func (c *Client) Notify(listener any) {
	c.listeners = append(c.listeners, listener)
}

func (c *Client) ConnectionChanged(connected bool) {
	c.asyncRunner(func() {
		model.Emit(c.listeners, func(listener model.ConnectionChangedListener) {
			listener.ConnectionChanged(connected)
		})
	})
}

func (c *Client) Close() {
	<-c.opened
	c.keyer.Close()
}

func (c *Client) IsConnected() bool {
	return c.keyer.IsOpen()
}

func (c *Client) Speed(wpm int) {
	c.keyer.Speed(wpm)
}

func (c *Client) Send(text string) {
	c.keyer.Send(text)
}

func (c *Client) Abort() {
	c.keyer.Abort()
}
