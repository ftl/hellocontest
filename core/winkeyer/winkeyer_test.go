package winkeyer

import (
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewClient_EmptyAddress(t *testing.T) {
	client, err := NewClient("", func(f func()) { f() })

	assert.Error(t, err)
	assert.Nil(t, client)
}

func TestClient_OpensInTheBackground(t *testing.T) {
	keyer := newFakeKeyer()
	client := newClient(keyer, func(f func()) { f() })

	assert.Eventually(t, keyer.openCalled, time.Second, time.Millisecond)
	assert.Equal(t, []string{"Notify", "Open true"}, keyer.recordedCalls())

	close(keyer.openGate)
	<-client.opened
}

func TestClient_ForwardsToTheKeyer(t *testing.T) {
	keyer := newFakeKeyer()
	close(keyer.openGate)
	client := newClient(keyer, func(f func()) { f() })
	<-client.opened
	keyer.open = true

	assert.True(t, client.IsConnected())
	client.Speed(25)
	client.Send("cq test")
	client.Abort()

	assert.Equal(t, []string{"Notify", "Open true", "Speed 25", "Send cq test", "Abort"}, keyer.recordedCalls())
}

func TestClient_ConnectionChangedUsesTheAsyncRunner(t *testing.T) {
	keyer := newFakeKeyer()
	close(keyer.openGate)
	var queued []func()
	client := newClient(keyer, func(f func()) { queued = append(queued, f) })
	<-client.opened
	listener := &connectionListener{}
	client.Notify(listener)

	keyer.listener.ConnectionChanged(true)
	assert.Empty(t, listener.events)
	require.Len(t, queued, 1)

	queued[0]()
	assert.Equal(t, []bool{true}, listener.events)
}

func TestClient_CloseWaitsForTheOpen(t *testing.T) {
	keyer := newFakeKeyer()
	client := newClient(keyer, func(f func()) { f() })
	closed := make(chan struct{})
	go func() {
		client.Close()
		close(closed)
	}()

	assert.Eventually(t, keyer.openCalled, time.Second, time.Millisecond)
	assert.Never(t, func() bool {
		select {
		case <-closed:
			return true
		default:
			return false
		}
	}, 50*time.Millisecond, time.Millisecond)

	close(keyer.openGate)
	<-closed
	assert.Equal(t, []string{"Notify", "Open true", "Close"}, keyer.recordedCalls())
}

type fakeKeyer struct {
	openGate chan struct{}
	open     bool
	listener interface{ ConnectionChanged(bool) }

	// callsMutex protects calls
	callsMutex sync.Mutex
	calls      []string
}

func newFakeKeyer() *fakeKeyer {
	return &fakeKeyer{openGate: make(chan struct{})}
}

func (k *fakeKeyer) record(call string) {
	k.callsMutex.Lock()
	defer k.callsMutex.Unlock()
	k.calls = append(k.calls, call)
}

func (k *fakeKeyer) recordedCalls() []string {
	k.callsMutex.Lock()
	defer k.callsMutex.Unlock()
	return append([]string{}, k.calls...)
}

func (k *fakeKeyer) openCalled() bool {
	for _, call := range k.recordedCalls() {
		if call == "Open true" || call == "Open false" {
			return true
		}
	}
	return false
}

func (k *fakeKeyer) Open(automaticReconnect bool) (bool, error) {
	if automaticReconnect {
		k.record("Open true")
	} else {
		k.record("Open false")
	}
	<-k.openGate
	return false, nil
}

func (k *fakeKeyer) Close() error {
	k.record("Close")
	return nil
}

func (k *fakeKeyer) IsOpen() bool {
	return k.open
}

func (k *fakeKeyer) Speed(wpm int) error {
	k.record("Speed " + strconv.Itoa(wpm))
	return nil
}

func (k *fakeKeyer) Send(text string) error {
	k.record("Send " + text)
	return nil
}

func (k *fakeKeyer) Abort() error {
	k.record("Abort")
	return nil
}

func (k *fakeKeyer) Notify(listener any) {
	k.record("Notify")
	k.listener = listener.(interface{ ConnectionChanged(bool) })
}

type connectionListener struct {
	events []bool
}

func (l *connectionListener) ConnectionChanged(connected bool) {
	l.events = append(l.events, connected)
}
