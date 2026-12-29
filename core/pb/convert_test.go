package pb

import (
	"errors"
	"testing"

	"github.com/ftl/hamradio/callsign"
	"github.com/stretchr/testify/assert"

	"github.com/ftl/hellocontest/core/model"
)

var testParser = model.CallsignParserFunc(callsign.Parse)

var failingParser = model.CallsignParserFunc(func(string) (model.Callsign, error) {
	return model.Callsign{}, errors.New("failing parser")
})

func TestConversionsUseTheCallsignParser(t *testing.T) {
	pbQSO := QSOToPB(model.QSO{Callsign: callsign.MustParse("DL1ABC"), Band: model.Band40m, Mode: model.ModeCW})
	pbStation := StationToPB(model.Station{Callsign: callsign.MustParse("DL1ABC")})
	pbQTC := &QTC{Timestamp: 1, Band: "40m", Mode: "CW", TheirCallsign: "DL1ABC", QtcCallsign: "DL2ABC"}

	_, err := ToQSO(pbQSO, testParser)
	assert.NoError(t, err)
	_, err = ToQSO(pbQSO, failingParser)
	assert.Error(t, err)

	station, _ := ToStation(pbStation, testParser)
	assert.Equal(t, "DL1ABC", station.Callsign.String())
	station, _ = ToStation(pbStation, failingParser)
	assert.Equal(t, model.Callsign{}, station.Callsign)

	_, err = ToQTC(pbQTC, testParser)
	assert.NoError(t, err)
	_, err = ToQTC(pbQTC, failingParser)
	assert.Error(t, err)
}

func TestStationBandplanRoundtrip(t *testing.T) {
	station := model.Station{Bandplan: "iaru-region-2"}
	got, err := ToStation(StationToPB(station), testParser)
	if err != nil {
		t.Fatal(err)
	}
	if got.Bandplan != "iaru-region-2" {
		t.Errorf("bandplan = %q, want %q", got.Bandplan, "iaru-region-2")
	}
}

func TestStationBandplanEmptyDefaultsToRegion1(t *testing.T) {
	got, err := ToStation(StationToPB(model.Station{}), testParser)
	if err != nil {
		t.Fatal(err)
	}
	if got.Bandplan != model.DefaultBandplanID {
		t.Errorf("bandplan = %q, want default %q", got.Bandplan, model.DefaultBandplanID)
	}
}

func TestContestDetailedMultisRoundtrip(t *testing.T) {
	for _, detailedMultis := range []bool{false, true} {
		got, err := ToContest(ContestToPB(model.Contest{DetailedMultis: detailedMultis}))
		if err != nil {
			t.Fatal(err)
		}
		if got.DetailedMultis != detailedMultis {
			t.Errorf("detailed multis = %v, want %v", got.DetailedMultis, detailedMultis)
		}
	}
}
