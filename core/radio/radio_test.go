package radio

import (
	"testing"

	"github.com/ftl/hamradio/bandplan"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ftl/hellocontest/core/model"
)

func TestSelectKeyer_DifferentNameClosesTheOldKeyer(t *testing.T) {
	setup := newTestSetup()

	require.NoError(t, setup.controller.SelectKeyer("wk"))
	require.NoError(t, setup.controller.SelectKeyer("cw"))

	require.Len(t, setup.created, 2)
	assert.Equal(t, []string{"Abort", "Close"}, setup.created[0].calls)
	assert.Empty(t, setup.created[1].calls)
	assert.Equal(t, "cw", setup.controller.Keyer())
}

func TestSelectKeyer_SameNameKeepsTheKeyer(t *testing.T) {
	setup := newTestSetup()

	require.NoError(t, setup.controller.SelectKeyer("wk"))
	require.NoError(t, setup.controller.SelectKeyer("wk"))

	require.Len(t, setup.created, 1)
	assert.Empty(t, setup.created[0].calls)
}

func TestSelectKeyer_RadioAsKeyerIsNotClosed(t *testing.T) {
	setup := newTestSetup()
	require.NoError(t, setup.controller.SelectRadio("demo radio"))
	radioAsKeyer := &fakeKeyer{}
	setup.controller.activeKeyer = radioAsKeyer

	require.NoError(t, setup.controller.SelectKeyer("cw"))

	assert.Equal(t, []string{"Abort"}, radioAsKeyer.calls)
	assert.Equal(t, "cw", setup.controller.Keyer())
}

func TestStop_ClosesTheKeyer(t *testing.T) {
	setup := newTestSetup()
	require.NoError(t, setup.controller.SelectKeyer("wk"))

	setup.controller.Stop()

	assert.Equal(t, []string{"Abort", "Close"}, setup.created[0].calls)
	assert.Empty(t, setup.controller.Keyer())
}

func TestStop_RadioAsKeyerIsNotClosed(t *testing.T) {
	setup := newTestSetup()
	require.NoError(t, setup.controller.SelectRadio("demo radio"))
	radioAsKeyer := &fakeKeyer{}
	setup.controller.activeKeyer = radioAsKeyer

	setup.controller.Stop()

	assert.Equal(t, []string{"Abort"}, radioAsKeyer.calls)
}

func TestSelectRadio_SameKeyerNameKeepsTheKeyer(t *testing.T) {
	setup := newTestSetup()

	require.NoError(t, setup.controller.SelectRadio("demo wk"))
	require.NoError(t, setup.controller.SelectRadio("demo wk 2"))

	require.Len(t, setup.created, 1)
	assert.Empty(t, setup.created[0].calls)
	assert.Equal(t, "wk", setup.controller.Keyer())
}

func TestSelectRadio_DifferentKeyerNameClosesTheOldKeyer(t *testing.T) {
	setup := newTestSetup()

	require.NoError(t, setup.controller.SelectRadio("demo wk"))
	require.NoError(t, setup.controller.SelectRadio("demo cw"))

	require.Len(t, setup.created, 2)
	assert.Equal(t, []string{"Abort", "Close"}, setup.created[0].calls)
	assert.Equal(t, "cw", setup.controller.Keyer())
}

func TestSelectRadio_NoKeyerClosesTheOldKeyer(t *testing.T) {
	setup := newTestSetup()

	require.NoError(t, setup.controller.SelectRadio("demo wk"))
	require.NoError(t, setup.controller.SelectRadio("demo without keyer"))

	assert.Equal(t, []string{"Abort", "Close"}, setup.created[0].calls)
	assert.Empty(t, setup.controller.Keyer())
}

func TestSelectRadio_RadioAsKeyerFollowsTheNewRadio(t *testing.T) {
	setup := newTestSetup()

	require.NoError(t, setup.controller.SelectRadio("demo radio"))
	oldRadio := setup.controller.activeRadio
	require.NoError(t, setup.controller.SelectRadio("demo radio 2"))

	assert.NotSame(t, oldRadio, setup.controller.activeRadio)
	assert.Equal(t, radioKeyer{setup.controller.activeRadio}, setup.controller.activeKeyer)
	assert.Equal(t, model.RadioKeyer, setup.controller.Keyer())
	assert.Empty(t, setup.created)
}

func TestSelectKeyer_UnknownKeyerType(t *testing.T) {
	keyers := []model.Keyer{{Name: "unknown", Type: "unknown"}}
	controller := NewController(nil, keyers, bandplan.IARURegion1, func(f func()) { f() })

	err := controller.SelectKeyer("unknown")

	assert.Error(t, err)
	assert.Empty(t, controller.Keyer())
}

type testSetup struct {
	controller *Controller
	created    []*fakeKeyer
}

func newTestSetup() *testSetup {
	radios := []model.Radio{
		{Name: "demo wk", Type: model.RadioTypeDemo, Keyer: "wk"},
		{Name: "demo wk 2", Type: model.RadioTypeDemo, Keyer: "wk"},
		{Name: "demo cw", Type: model.RadioTypeDemo, Keyer: "cw"},
		{Name: "demo without keyer", Type: model.RadioTypeDemo},
		{Name: "demo radio", Type: model.RadioTypeDemo, Keyer: model.RadioKeyer},
		{Name: "demo radio 2", Type: model.RadioTypeDemo, Keyer: model.RadioKeyer},
	}
	keyers := []model.Keyer{
		{Name: "wk", Type: model.KeyerTypeWinKeyer, Address: "/dev/ttyUSB0"},
		{Name: "cw", Type: model.KeyerTypeCWDaemon, Address: "localhost:6789"},
	}
	result := &testSetup{
		controller: NewController(radios, keyers, bandplan.IARURegion1, func(f func()) { f() }),
	}
	result.controller.newKeyer = func(model.Keyer) (keyer, error) {
		created := &fakeKeyer{}
		result.created = append(result.created, created)
		return created, nil
	}
	return result
}

type fakeKeyer struct {
	calls []string
}

func (k *fakeKeyer) IsConnected() bool { return false }
func (k *fakeKeyer) Speed(int)         {}
func (k *fakeKeyer) Send(string)       {}
func (k *fakeKeyer) Abort()            { k.calls = append(k.calls, "Abort") }
func (k *fakeKeyer) Close()            { k.calls = append(k.calls, "Close") }
func (k *fakeKeyer) Notify(any)        {}
