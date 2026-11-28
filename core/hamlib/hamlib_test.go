package hamlib

import (
	"testing"
	"time"

	"github.com/ftl/hamradio/bandplan"
	hl "github.com/ftl/hl-go"
	"github.com/stretchr/testify/assert"

	"github.com/ftl/hellocontest/core/model"
)

func TestSetFrequencyCoalescesCommands(t *testing.T) {
	c := New("localhost:4532", bandplan.IARURegion1, "", "", nil)
	c.loopRunning.Store(true)

	c.SetFrequency(model.VFO1, 3500000)
	c.SetFrequency(model.VFO1, 3500100)
	c.SetFrequency(model.VFO1, 3500200)

	assert.Len(t, c.do, 1, "only one frequency command must be queued")
	assert.Equal(t, model.Frequency(3500200), c.takePendingFrequency(model.VFO1), "the queued command must use the most recent frequency")
}

func TestSetFrequencyQueuesAgainAfterTheCommandWasTaken(t *testing.T) {
	c := New("localhost:4532", bandplan.IARURegion1, "", "", nil)
	c.loopRunning.Store(true)

	c.SetFrequency(model.VFO1, 3500000)
	<-c.do
	c.takePendingFrequency(model.VFO1)
	c.SetFrequency(model.VFO1, 3500100)

	assert.Len(t, c.do, 1)
	assert.Equal(t, model.Frequency(3500100), c.takePendingFrequency(model.VFO1))
}

func TestSetFrequencyCoalescesPerVFO(t *testing.T) {
	c := New("localhost:4532", bandplan.IARURegion1, "", "", nil)
	c.loopRunning.Store(true)

	c.SetFrequency(model.VFO1, 3500000)
	c.SetFrequency(model.VFO2, 7000000)

	assert.Len(t, c.do, 2)
}

func TestSetFrequencyDoesNotBlockTheQueueIfTheLoopIsNotRunning(t *testing.T) {
	c := New("localhost:4532", bandplan.IARURegion1, "", "", nil)

	c.SetFrequency(model.VFO1, 3500000)
	c.loopRunning.Store(true)
	c.SetFrequency(model.VFO1, 3500100)

	assert.Len(t, c.do, 1, "the command must be queued once the loop is running")
}

func TestEmitUsesTheAsyncRunner(t *testing.T) {
	testCases := []struct {
		desc string
		emit func(c *Client)
	}{
		{
			// the client must know both VFOs, otherwise it ignores the change
			desc: "current VFO changed",
			emit: func(c *Client) { c.emitCurrentVFOChanged(hl.VFOA, hl.VFOB) },
		},
		{
			desc: "TX VFO changed",
			emit: func(c *Client) { c.emitTXVFOChanged(model.VFO1) },
		},
		{
			desc: "change notifications",
			emit: func(c *Client) {
				c.emitChangeNotifications(model.VFO1, vfoState{frequency: 3500000}, vfoState{frequency: 3500100})
			},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			runCount := 0
			c := New("localhost:4532", bandplan.IARURegion1, string(hl.VFOA), string(hl.VFOB), func(f func()) {
				runCount++
				f()
			})

			tc.emit(c)

			assert.Equal(t, 1, runCount, "the listeners must be notified through the async runner")
		})
	}
}

func TestEmitPolledChanges_TheFrequencyOfTheCurrentVFOOnAnotherVFOIsNotEmitted(t *testing.T) {
	c, bands := setupPolledClient(t)
	t0 := time.Now()

	c.emitPolledChanges(hl.VFOA, settledVFOs(), t0)
	// the rig reports the current VFO for both VFOs right after a VFO switch
	c.emitPolledChanges(hl.VFOA, collidingVFOs(), t0.Add(500*time.Millisecond))
	c.emitPolledChanges(hl.VFOA, collidingVFOs(), t0.Add(1000*time.Millisecond))
	c.emitPolledChanges(hl.VFOA, settledVFOs(), t0.Add(1500*time.Millisecond))

	assert.Equal(t, []bandChange{
		{vfo: model.VFO1, band: model.Band10m},
		{vfo: model.VFO2, band: model.Band15m},
	}, *bands, "the reports during the switch never reach the listeners")
	assert.Equal(t, model.Band15m, c.lastState[model.VFO2].band, "VFO2 keeps its band")
}

func TestEmitPolledChanges_TwoVFOsOnOneFrequencyAreEmittedWhenTheyStay(t *testing.T) {
	c, bands := setupPolledClient(t)
	t0 := time.Now()

	c.emitPolledChanges(hl.VFOA, settledVFOs(), t0)
	c.emitPolledChanges(hl.VFOA, collidingVFOs(), t0.Add(500*time.Millisecond))
	c.emitPolledChanges(hl.VFOA, collidingVFOs(), t0.Add(2500*time.Millisecond))

	assert.Equal(t, bandChange{vfo: model.VFO2, band: model.Band10m}, (*bands)[2],
		"the rig is believed when it keeps reporting the same frequency")
}

func TestEmitPolledChanges_AnotherFrequencyOnAnotherVFOIsEmittedAtOnce(t *testing.T) {
	c, bands := setupPolledClient(t)
	t0 := time.Now()
	changed := settledVFOs()
	changed[model.VFO2] = vfoState{vfo: hl.VFOB, band: model.Band20m, frequency: 14000000}

	c.emitPolledChanges(hl.VFOA, settledVFOs(), t0)
	c.emitPolledChanges(hl.VFOA, changed, t0.Add(500*time.Millisecond))

	assert.Equal(t, bandChange{vfo: model.VFO2, band: model.Band20m}, (*bands)[2], "no settling time without a collision")
}

func TestEmitPolledChanges_TheCurrentVFOIsNeverDelayed(t *testing.T) {
	c, bands := setupPolledClient(t)
	state := []vfoState{{vfo: hl.VFOA, band: model.Band10m, frequency: 28000000}, {vfo: hl.VFOB}}

	c.emitPolledChanges(hl.VFOA, state, time.Now())

	assert.Equal(t, []bandChange{{vfo: model.VFO1, band: model.Band10m}}, *bands)
}

func settledVFOs() []vfoState {
	return []vfoState{
		{vfo: hl.VFOA, band: model.Band10m, frequency: 28000000},
		{vfo: hl.VFOB, band: model.Band15m, frequency: 21000000},
	}
}

func collidingVFOs() []vfoState {
	result := settledVFOs()
	result[model.VFO2] = vfoState{vfo: hl.VFOB, band: model.Band10m, frequency: 28000000}
	return result
}

func setupPolledClient(t *testing.T) (*Client, *[]bandChange) {
	t.Helper()
	c := New("localhost:4532", bandplan.IARURegion1, "VFOA", "VFOB", func(f func()) { f() })
	spy := new(bandChangeSpy)
	c.Notify(spy)
	return c, &spy.changes
}

type bandChange struct {
	vfo  model.VFOID
	band model.Band
}

type bandChangeSpy struct {
	changes []bandChange
}

func (s *bandChangeSpy) VFOBandChanged(vfo model.VFOID, band model.Band) {
	s.changes = append(s.changes, bandChange{vfo: vfo, band: band})
}
