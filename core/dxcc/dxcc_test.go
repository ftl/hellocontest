package dxcc

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ftl/hamradio/dxcc"
)

func newTestFinder(t *testing.T) *Finder {
	t.Helper()
	entities, err := dxcc.EmbeddedPrefixes()
	require.NoError(t, err)
	return newFinder(entities)
}

func TestFinder_Find(t *testing.T) {
	testCases := []struct {
		input            string
		expectedName     string
		expectedARRLName string
	}{
		{"DL1ABC", "Fed. Rep. of Germany", "Fed. Rep. of Germany"},
		{"UA1ABC/9", "Asiatic Russia", "Asiatic Russia"},
		{"VP2E/K1ABC", "Anguilla", "Anguilla"},
		{"K1ABC/IG9", "African Italy", "Italy"},
		{"IT9", "Sicily", "Italy"},
		{"DL1", "Fed. Rep. of Germany", "Fed. Rep. of Germany"},
	}
	for _, tc := range testCases {
		t.Run(tc.input, func(t *testing.T) {
			finder := newTestFinder(t)

			entity, found := finder.Find(tc.input)
			require.True(t, found)
			assert.Equal(t, tc.expectedName, entity.Name)

			finder.onlyARRLCompliant = true
			entity, found = finder.Find(tc.input)
			require.True(t, found)
			assert.Equal(t, tc.expectedARRLName, entity.Name)
		})
	}
}

func TestFinder_NotAvailable(t *testing.T) {
	fallback, err := dxcc.EmbeddedPrefixes()
	require.NoError(t, err)
	finder := newLoadingFinder(fallback)

	_, found := finder.Find("DL1ABC")
	assert.False(t, found)

	call, err := finder.Parser().Parse("DL1ABC/P")
	require.NoError(t, err, "the shared parser uses the fallback until the finder is available")
	assert.Equal(t, "DL1ABC", call.BaseCall)
}

func TestFinder_Parser(t *testing.T) {
	finder := newTestFinder(t)

	call, err := finder.Parser().Parse("K9CS/KH8S")

	require.NoError(t, err)
	assert.Equal(t, "K9CS", call.BaseCall)
}

func TestCallsignPrefixes_UsesTheFallbackUntilTheFinderIsAvailable(t *testing.T) {
	entities, err := dxcc.EmbeddedPrefixes()
	require.NoError(t, err)
	finder := &Finder{available: make(chan struct{})}
	prefixes := NewCallsignPrefixes(finder, entities)

	class, _ := prefixes.Lookup("DL1ABC")
	assert.Equal(t, dxcc.CallsignMatch, class, "fallback")
	_, found := prefixes.Find("DL1ABC")
	assert.True(t, found, "fallback")
	_, found = prefixes.FindARRLCompliant("DL1ABC")
	assert.True(t, found, "fallback")

	finder.entities = dxcc.NewPrefixes()
	close(finder.available)

	class, _ = prefixes.Lookup("DL1ABC")
	assert.Equal(t, dxcc.NoMatch, class, "finder")
	_, found = prefixes.Find("DL1ABC")
	assert.False(t, found, "finder")
	_, found = prefixes.FindARRLCompliant("DL1ABC")
	assert.False(t, found, "finder")
}
