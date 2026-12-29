package settings

import (
	"errors"
	"testing"

	"github.com/ftl/conval"
	"github.com/ftl/hamradio/callsign"
	"github.com/stretchr/testify/assert"

	"github.com/ftl/hellocontest/core/dxcc"
	"github.com/ftl/hellocontest/core/model"
)

type recordingView struct {
	*nullView
	bandplanOptions []string
	bandplan        string
}

var testParser = model.CallsignParserFunc(callsign.Parse)

func TestEnterStationCallsignUsesTheCallsignParser(t *testing.T) {
	s := New(nil, nil, nil, nil, model.Station{}, model.Contest{}, model.CallsignParserFunc(func(string) (model.Callsign, error) {
		return model.Callsign{}, errors.New("failing parser")
	}))

	s.EnterStationCallsign("DL1ABC")
	s.EnterStationOperator("DL2ABC")

	assert.Equal(t, model.Callsign{}, s.station.Callsign)
	assert.Equal(t, model.Callsign{}, s.station.Operator)
}

func (v *recordingView) Ready() bool { return true }
func (v *recordingView) SetStationBandplanOptions(ids, labels []string) {
	v.bandplanOptions = ids
}
func (v *recordingView) SetStationBandplan(id string) { v.bandplan = id }

func TestShowSettingsSelectsConfiguredBandplan(t *testing.T) {
	station := model.Station{Bandplan: model.BandplanIARURegion3}
	s := New(nil, nil, nil, nil, station, model.Contest{}, testParser)

	view := &recordingView{nullView: new(nullView)}
	s.SetView(view)

	if view.bandplan != "iaru-region-3" {
		t.Errorf("selected bandplan = %q, want %q", view.bandplan, "iaru-region-3")
	}
}

// mirrors the New()-contest sequence: an old log (no bandplan -> region-1) is
// loaded, then Reset() restores the config default, then the dialog is shown.
func TestNewContestResetRestoresConfiguredBandplan(t *testing.T) {
	config := model.Station{Bandplan: model.BandplanIARURegion3}
	s := New(nil, nil, nil, nil, config, model.Contest{}, testParser)

	view := &recordingView{nullView: new(nullView)}
	s.SetView(view)

	s.SetStation(model.Station{Bandplan: model.BandplanIARURegion1}) // old log loaded
	s.Reset()
	s.showSettings()

	if view.bandplan != "iaru-region-3" {
		t.Errorf("after reset, selected bandplan = %q, want %q", view.bandplan, "iaru-region-3")
	}
}

type detailedMultisView struct {
	*nullView
	value   bool
	enabled bool
}

func (v *detailedMultisView) Ready() bool { return true }
func (v *detailedMultisView) SetContestDetailedMultis(value bool, enabled bool) {
	v.value = value
	v.enabled = enabled
}

// WAG counts the entities for a german station and the districts for all other stations,
// therefore only one property applies and the option stays disabled
var wagDefinition = &conval.Definition{Scoring: conval.Scoring{MultiRules: []conval.ScoringRule{
	{Property: conval.DXCCEntityProperty, MyCountry: []conval.DXCCEntity{"dl"}},
	{Property: "wag_district", MyCountry: []conval.DXCCEntity{conval.NotCountry, "dl"}},
}}}

// CQ WW counts zones and entities for every station
var cqwwDefinition = &conval.Definition{Scoring: conval.Scoring{MultiRules: []conval.ScoringRule{
	{Property: conval.CQZoneProperty},
	{Property: conval.DXCCEntityProperty},
}}}

type testEntities struct {
	entity dxcc.Prefix
}

func (e *testEntities) Find(string) (dxcc.Prefix, bool) {
	return e.entity, e.entity.PrimaryPrefix != ""
}

func TestShowSettingsOffersTheDetailedMultisOnlyWithSeveralProperties(t *testing.T) {
	tt := []struct {
		desc            string
		definition      *conval.Definition
		detailedMultis  bool
		expectedValue   bool
		expectedEnabled bool
	}{
		{desc: "two properties", definition: cqwwDefinition, detailedMultis: true, expectedValue: true, expectedEnabled: true},
		{desc: "two properties, option off", definition: cqwwDefinition, expectedEnabled: true},
		{desc: "one property for this station", definition: wagDefinition, detailedMultis: true},
		{desc: "no contest definition", detailedMultis: true},
	}
	for _, tc := range tt {
		t.Run(tc.desc, func(t *testing.T) {
			station := model.Station{Callsign: model.MustParseCallsign("DL1ABC")}
			contest := model.Contest{Definition: tc.definition, DetailedMultis: tc.detailedMultis}
			s := New(nil, nil, nil, nil, station, contest, testParser)
			s.SetDXCCEntities(&testEntities{entity: dxcc.Prefix{PrimaryPrefix: "DL", Continent: "EU"}})
			view := &detailedMultisView{nullView: new(nullView)}

			s.SetView(view)

			if view.value != tc.expectedValue {
				t.Errorf("value = %v, want %v", view.value, tc.expectedValue)
			}
			if view.enabled != tc.expectedEnabled {
				t.Errorf("enabled = %v, want %v", view.enabled, tc.expectedEnabled)
			}
		})
	}
}

type callHistorySpy struct {
	activatedFiles [][]string
	fieldNames     [][]string
	deactivated    int
}

func (h *callHistorySpy) Activate(filename string) {
	h.activatedFiles = append(h.activatedFiles, []string{filename})
}
func (h *callHistorySpy) Deactivate() { h.deactivated++ }
func (h *callHistorySpy) SelectFieldNames(fieldNames []string) {
	h.fieldNames = append(h.fieldNames, fieldNames)
}

func (h *callHistorySpy) lastActivatedFile() string {
	if len(h.activatedFiles) == 0 {
		return "<none>"
	}
	return h.activatedFiles[len(h.activatedFiles)-1][0]
}

// A new contest must not keep the call history of the contest before, see the settings of
// the default contest.
func TestNewContestResetDropsTheCallHistoryOfTheContestBefore(t *testing.T) {
	callHistory := new(callHistorySpy)
	s := New(nil, nil, nil, callHistory, model.Station{}, model.Contest{}, testParser)
	s.SetView(&recordingView{nullView: new(nullView)})
	s.SetContest(model.Contest{
		CallHistoryFilename:   "/home/dl1abc/contest.txt",
		CallHistoryFieldNames: []string{"name"},
	})

	s.Reset()

	if got := s.Contest().CallHistoryFilename; got != "" {
		t.Errorf("call history file of the new contest = %q, want %q", got, "")
	}
	if got := callHistory.lastActivatedFile(); got != "" {
		t.Errorf("activated call history file = %q, want %q", got, "")
	}
}
