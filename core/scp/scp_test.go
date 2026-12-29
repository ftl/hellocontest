package scp

import (
	"errors"
	"testing"

	"github.com/ftl/hamradio/callsign"
	"github.com/ftl/hamradio/scp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ftl/hellocontest/core/model"
)

func TestToAnnotatedCallsignsUsesTheCallsignParser(t *testing.T) {
	database := scp.NewDatabase()
	database.Add("DL1ABC")
	matches, err := database.Find("DL1ABC")
	require.NoError(t, err)

	actual := toAnnotatedCallsigns(matches, model.CallsignParserFunc(callsign.Parse))
	require.Len(t, actual, 1)
	assert.Equal(t, "DL1ABC", actual[0].Callsign.String())

	actual = toAnnotatedCallsigns(matches, model.CallsignParserFunc(func(string) (model.Callsign, error) {
		return model.Callsign{}, errors.New("failing parser")
	}))
	assert.Empty(t, actual, "an entry that the parser rejects is skipped")
}
