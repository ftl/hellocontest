package entry

import (
	"errors"
	"testing"
	"time"

	"github.com/ftl/conval"
	"github.com/ftl/hamradio/callsign"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/ftl/hellocontest/core/clock"
	"github.com/ftl/hellocontest/core/mocked"
	"github.com/ftl/hellocontest/core/model"
)

var testParser = model.CallsignParserFunc(callsign.Parse)

func TestEntryController_UsesTheCallsignParser(t *testing.T) {
	_, _, _, _, controller, _ := setupEntryTest()
	controller.activeField[controller.focusedVFO] = model.CallsignField
	controller.input[controller.focusedVFO].callsign = "DL1ABC"

	assert.Equal(t, ESMCallsignValid, controller.currentESMState())

	controller.callsignParser = model.CallsignParserFunc(func(string) (model.Callsign, error) {
		return model.Callsign{}, errors.New("failing parser")
	})
	assert.Equal(t, ESMCallsignInvalid, controller.currentESMState())
}

func TestEntryController_Clear(t *testing.T) {
	_, log, qsoList, _, controller, _ := setupEntryTestWithClassicExchangeFields()
	log.Activate()
	log.On("NextQSONumber").Return(model.QSONumber(1)).Once()
	log.On("LastExchange").Return([]string{"599", "001", ""}).Once()
	qsoList.Activate()
	qsoList.On("SelectLastQSO").Once()

	controller.Clear()

	assert.Equal(t, "599", controller.myReport, "my report")
	assert.Equal(t, "001", controller.myNumber, "my number")
	assert.Equal(t, []string{"599", "001", ""}, controller.myExchange, "my exchange")
	assert.Equal(t, "", controller.input[controller.focusedVFO].callsign, "callsign")
	assert.Equal(t, "599", controller.input[controller.focusedVFO].theirReport, "their report")
	assert.Equal(t, "", controller.input[controller.focusedVFO].theirNumber, "their number")
	assert.Equal(t, []string{"599", "", ""}, controller.input[controller.focusedVFO].theirExchange, "their exchange")
	assert.Equal(t, "160m", controller.input[controller.focusedVFO].band, "band")
	assert.Equal(t, "CW", controller.input[controller.focusedVFO].mode, "mode")
}

func TestEntryController_ClearView(t *testing.T) {
	_, log, qsoList, view, controller, _ := setupEntryTestWithClassicExchangeFields()
	log.Activate()
	log.On("NextQSONumber").Once().Return(model.QSONumber(1))
	log.On("LastExchange").Return([]string{"599", "001", ""}).Once()
	qsoList.Activate()
	qsoList.On("SelectLastQSO").Once()

	view.Activate()
	view.On("SetTheirExchange", mock.Anything, mock.Anything, mock.Anything)
	view.On("SetMyExchange", 1, "599").Once()
	view.On("SetMyExchange", 2, "001").Once()
	view.On("SetMyExchange", 3, "").Once()
	view.On("SetFrequency", mock.Anything, mock.Anything)
	view.On("SetCallsign", mock.Anything, mock.Anything)
	view.On("SetBand", mock.Anything, mock.Anything)
	view.On("SetMode", mock.Anything, mock.Anything)
	view.On("SetActiveField", model.VFO1, model.CallsignField).Once()
	view.On("SetDuplicateMarker", model.VFO1, false).Once()
	view.On("SetEditingMarker", model.VFO1, false).Once()
	view.On("ClearMessage", model.VFO1).Once()

	controller.Clear()

	view.AssertExpectations(t)
}

func TestEntryController_EnterNewCallsign(t *testing.T) {
	_, log, _, view, controller, _ := setupEntryTestWithClassicExchangeFields()
	log.Activate()
	log.On("NextQSONumber").Return(model.QSONumber(1))
	log.On("FindDuplicateQSOs", mock.Anything, mock.Anything, mock.Anything).Return([]model.QSO{})

	view.Activate()
	view.On("SetDuplicateMarker", model.VFO1, false).Once()
	view.On("ClearMessage", model.VFO1).Once()
	view.On("SetActiveField", model.VFO1, model.TheirExchangeField(1)).Once()

	controller.Enter("DL1ABC")
	controller.GotoNextField()

	assert.Equal(t, "DL1ABC", controller.input[controller.focusedVFO].callsign)

	log.AssertExpectations(t)
	view.AssertExpectations(t)
}

func TestEntryController_EnterDuplicateCallsign(t *testing.T) {
	_, log, _, view, controller, _ := setupEntryTestWithClassicExchangeFields()

	dl1abc := model.MustParseCallsign("DL1ABC")
	qso := model.QSO{
		Callsign:      dl1abc,
		Band:          model.Band20m,
		Mode:          model.ModeSSB,
		TheirReport:   model.RST("599"),
		TheirNumber:   12,
		TheirExchange: []string{"599", "012", ""},
		MyReport:      model.RST("559"),
		MyNumber:      1,
		MyExchange:    []string{"599", "001", ""},
	}

	log.Activate()
	log.On("NextQSONumber").Return(model.QSONumber(1))
	log.On("FindDuplicateQSOs", dl1abc, model.Band160m, model.ModeCW).Return([]model.QSO{qso}).Twice()

	view.Activate()
	view.On("SetDuplicateMarker", model.VFO1, true).Once()
	view.On("ShowMessage", model.VFO1, mock.Anything).Once()
	view.On("SetActiveField", model.VFO1, model.CallsignField).Once()
	view.On("SetActiveField", model.VFO1, model.TheirExchangeField(1)).Once()
	// view.On("SetTheirExchange", mock.Anything, mock.Anything) // TODO implement the prediction with the new exchange fields

	controller.Enter("DL1ABC")
	controller.GotoNextField()

	assert.False(t, controller.editing)
	log.AssertExpectations(t)
	view.AssertExpectations(t)
}

func TestEntryController_EnterFrequency(t *testing.T) {
	_, _, _, view, controller, _ := setupEntryTest()

	view.Activate()
	view.On("SetCallsign", mock.Anything, "")

	controller.Enter("7028")
	controller.EnterPressed()

	assert.Equal(t, "", controller.input[controller.focusedVFO].callsign)

	view.AssertExpectations(t)
}

func TestEntryController_LogNewQSO(t *testing.T) {
	clock, log, qsoList, _, controller, _ := setupEntryTestWithClassicExchangeFields()

	dl1abc := model.MustParseCallsign("DL1ABC")
	qso := model.QSO{
		Callsign:      dl1abc,
		Time:          clock.Now(),
		Frequency:     1810000,
		Band:          model.Band40m,
		Mode:          model.ModeCW,
		TheirReport:   model.RST("559"),
		TheirNumber:   2,
		TheirExchange: []string{"559", "002", "thx"},
		MyReport:      model.RST("579"),
		MyNumber:      1,
		MyExchange:    []string{"579", "001", "myx"},
	}

	log.Activate()
	log.On("NextQSONumber").Return(model.QSONumber(1))
	log.On("LastExchange").Return([]string{"599", "001", ""})
	log.On("AddQSO", qso).Once()
	log.On("FindDuplicateQSOs", dl1abc, mock.Anything, mock.Anything).Return([]model.QSO{})
	qsoList.Activate()
	qsoList.On("SelectLastQSO").Twice()

	controller.Clear()
	controller.SetActiveField(model.BandField)
	controller.Enter("40m")
	controller.SetActiveField(model.ModeField)
	controller.Enter("CW")
	controller.SetActiveField(model.MyExchangeField(1))
	controller.Enter("579")
	controller.SetActiveField(model.MyExchangeField(3))
	controller.Enter("myx")
	controller.GotoNextField()

	controller.Enter("DL1ABC")
	controller.GotoNextField()
	controller.Enter("559")
	controller.GotoNextField()
	controller.Enter("2")
	controller.GotoNextField()
	controller.Enter("thx")

	controller.EnterPressed()

	log.AssertExpectations(t)
	qsoList.AssertExpectations(t)
	assert.Equal(t, model.CallsignField, controller.activeField[controller.focusedVFO])
}

func TestEntryController_LogWithWrongCallsign(t *testing.T) {
	_, log, _, view, controller, _ := setupEntryTest()
	log.Activate()
	log.On("NextQSONumber").Return(model.QSONumber(1))

	view.Activate()
	view.On("SetActiveField", model.VFO1, model.CallsignField).Once()
	view.On("ShowMessage", model.VFO1, mock.Anything).Once()

	controller.Enter("DL")
	controller.EnterPressed()

	view.AssertExpectations(t)
	log.AssertNotCalled(t, "Log", mock.Anything)
	assert.Equal(t, model.CallsignField, controller.activeField[controller.focusedVFO])
}

func TestEntryController_LogWithInvalidTheirReport(t *testing.T) {
	_, log, _, view, controller, _ := setupEntryTestWithClassicExchangeFields()

	controller.SetActiveField(model.BandField)
	controller.Enter("40m")
	controller.SetActiveField(model.ModeField)
	controller.Enter("CW")
	controller.GotoNextField()
	controller.Enter("DL1ABC")
	controller.GotoNextField()
	controller.Enter("000")

	log.Activate()
	log.On("NextQSONumber").Return(model.QSONumber(1))
	view.Activate()
	view.On("SetActiveField", model.VFO1, model.TheirExchangeField(1)).Once()
	view.On("ShowMessage", model.VFO1, mock.Anything).Once()

	controller.EnterPressed()

	view.AssertExpectations(t)
	log.AssertNotCalled(t, "Log", mock.Anything)
	assert.Equal(t, model.TheirExchangeField(1), controller.activeField[controller.focusedVFO])
}

func TestEntryController_LogWithWrongTheirNumber(t *testing.T) {
	_, log, _, view, controller, _ := setupEntryTestWithClassicExchangeFields()

	controller.SetActiveField(model.BandField)
	controller.Enter("40m")
	controller.SetActiveField(model.ModeField)
	controller.Enter("CW")
	controller.GotoNextField()
	controller.Enter("DL1ABC")
	controller.GotoNextField()
	controller.Enter("559")
	controller.GotoNextField()
	controller.Enter("abc")

	log.Activate()
	log.On("NextQSONumber").Return(model.QSONumber(1))
	view.Activate()
	view.On("SetActiveField", model.VFO1, model.TheirExchangeField(2)).Once()
	view.On("ShowMessage", model.VFO1, mock.Anything).Once()

	controller.EnterPressed()

	view.AssertExpectations(t)
	log.AssertNotCalled(t, "Log", mock.Anything)
	assert.Equal(t, model.TheirExchangeField(2), controller.activeField[controller.focusedVFO])
}

func TestEntryController_LogWithoutMandatoryTheirNumber(t *testing.T) {
	_, log, _, view, controller, _ := setupEntryTestWithClassicExchangeFields()

	controller.SetActiveField(model.BandField)
	controller.Enter("40m")
	controller.SetActiveField(model.ModeField)
	controller.Enter("CW")
	controller.GotoNextField()
	controller.Enter("DL1ABC")
	controller.GotoNextField()
	controller.Enter("559")

	log.Activate()
	log.On("NextQSONumber").Return(model.QSONumber(1))
	view.Activate()
	view.On("SetActiveField", model.VFO1, model.TheirExchangeField(2)).Once()
	view.On("ShowMessage", model.VFO1, mock.Anything).Once()

	controller.EnterPressed()

	view.AssertExpectations(t)
	log.AssertNotCalled(t, "Log", mock.Anything)
	assert.Equal(t, model.TheirExchangeField(2), controller.activeField[controller.focusedVFO])
}

func TestEntryController_LogWithInvalidMyReport(t *testing.T) {
	_, log, _, view, controller, _ := setupEntryTestWithClassicExchangeFields()

	controller.SetActiveField(model.BandField)
	controller.Enter("40m")
	controller.SetActiveField(model.ModeField)
	controller.Enter("CW")
	controller.SetActiveField(model.MyExchangeField(1))
	controller.Enter("000")
	controller.GotoNextField()
	controller.Enter("DL1ABC")
	controller.GotoNextField()
	controller.Enter("559")
	controller.GotoNextField()
	controller.Enter("1")
	controller.GotoNextField()
	controller.Enter("abc")

	log.Activate()
	log.On("NextQSONumber").Return(model.QSONumber(1))
	view.Activate()
	view.On("SetActiveField", model.VFO1, model.MyExchangeField(1)).Once()
	view.On("ShowMessage", model.VFO1, mock.Anything).Once()

	controller.EnterPressed()

	view.AssertExpectations(t)
	log.AssertNotCalled(t, "Log", mock.Anything)
	assert.Equal(t, model.MyExchangeField(1), controller.activeField[controller.focusedVFO])
}

func TestEntryController_EnterCallsignCheckForDuplicateAndShowMessage(t *testing.T) {
	clock, log, _, view, controller, _ := setupEntryTest()
	log.Activate()
	log.On("NextQSONumber").Return(model.QSONumber(1))
	view.Activate()

	dl1ab := model.MustParseCallsign("DL1AB")
	dl1abc := model.MustParseCallsign("DL1ABC")
	qso := model.QSO{
		Callsign:    dl1ab,
		Time:        clock.Now(),
		TheirReport: model.RST("559"),
		TheirNumber: 12,
		MyReport:    model.RST("579"),
		MyNumber:    12,
	}

	log.On("FindDuplicateQSOs", dl1ab, mock.Anything, mock.Anything).Once().Return([]model.QSO{qso})
	view.On("ShowMessage", model.VFO1, mock.Anything).Once()
	view.On("SetActiveField", model.VFO1, mock.Anything).Once()
	controller.Enter("DL1AB")
	view.AssertExpectations(t)

	log.On("FindDuplicateQSOs", dl1abc, mock.Anything, mock.Anything).Once().Return([]model.QSO{})
	view.On("ClearMessage", model.VFO1).Once()
	controller.Enter("DL1ABC")
	view.AssertExpectations(t)
}

func TestEntryController_LogDuplicateQSO(t *testing.T) {
	clock, log, qsoList, _, controller, _ := setupEntryTestWithClassicExchangeFields()

	dl1abc := model.MustParseCallsign("DL1ABC")
	qso := model.QSO{
		Callsign:      dl1abc,
		Time:          clock.Now().Add(-1 * time.Minute),
		Frequency:     1810000,
		Band:          model.Band40m,
		Mode:          model.ModeCW,
		TheirReport:   model.RST("559"),
		TheirNumber:   12,
		TheirExchange: []string{"559", "012", "thx"},
		MyReport:      model.RST("579"),
		MyNumber:      1,
		MyExchange:    []string{"579", "001", "myx"},
	}
	dupe := model.QSO{
		Callsign:      dl1abc,
		Time:          clock.Now(),
		Frequency:     1810000,
		Band:          model.Band40m,
		Mode:          model.ModeCW,
		TheirReport:   model.RST("569"),
		TheirNumber:   12,
		TheirExchange: []string{"569", "012", "thx"},
		MyReport:      model.RST("579"),
		MyNumber:      2,
		MyExchange:    []string{"579", "002", "myx"},
	}

	log.Activate()
	log.On("NextQSONumber").Return(model.QSONumber(2))
	log.On("LastExchange").Return([]string{"599", "001", ""})
	log.On("AddQSO", dupe).Once()
	log.On("FindDuplicateQSOs", dl1abc, mock.Anything, mock.Anything).Return([]model.QSO{qso})
	qsoList.Activate()
	qsoList.On("SelectLastQSO").Twice()

	controller.Clear()
	controller.SetActiveField(model.BandField)
	controller.Enter("40m")
	controller.SetActiveField(model.ModeField)
	controller.Enter("CW")
	controller.SetActiveField(model.MyExchangeField(1))
	controller.Enter("579")
	controller.SetActiveField(model.MyExchangeField(3))
	controller.Enter("myx")
	controller.GotoNextField()

	controller.Enter("DL1ABC")
	controller.GotoNextField()
	controller.Enter("569")
	controller.GotoNextField()
	controller.Enter("012")
	controller.GotoNextField()
	controller.Enter("thx")

	controller.EnterPressed()

	log.AssertExpectations(t)
	qsoList.AssertExpectations(t)
	assert.Equal(t, model.CallsignField, controller.activeField[controller.focusedVFO])
}

func TestEntryController_SelectRowForEditing(t *testing.T) {
	clock, _, _, view, controller, _ := setupEntryTestWithClassicExchangeFields()
	view.Activate()

	dl1abc := model.MustParseCallsign("DL1ABC")
	qso := model.QSO{
		Band:          model.Band80m,
		Mode:          model.ModeCW,
		Callsign:      dl1abc,
		Time:          clock.Now(),
		TheirReport:   model.RST("559"),
		TheirNumber:   12,
		TheirExchange: []string{"559", "012", "A01"},
		MyReport:      model.RST("579"),
		MyNumber:      34,
		MyExchange:    []string{"579", "034", "B36"},
	}

	view.On("SetBand", mock.Anything, mock.Anything)
	view.On("SetFrequency", mock.Anything, mock.Anything)
	view.On("SetMode", mock.Anything, mock.Anything)
	view.On("SetCallsign", mock.Anything, mock.Anything)
	view.On("SetTheirExchange", mock.Anything, mock.Anything, mock.Anything)
	view.On("SetMyExchange", 1, "579").Once()
	view.On("SetMyExchange", 2, "034").Once()
	view.On("SetMyExchange", 3, "B36").Once()
	view.On("SetActiveField", model.VFO1, model.CallsignField).Once()
	view.On("SetEditingMarker", model.VFO1, true).Once()

	controller.QSOSelected(qso)

	assertQSOInput(t, qso, controller)

	view.AssertExpectations(t)
}

func TestEntryController_EditQSO(t *testing.T) {
	clock, log, _, _, controller, _ := setupEntryTestWithClassicExchangeFields()

	dl1abc := model.MustParseCallsign("DL1ABC")
	dl2abc := model.MustParseCallsign("DL2ABC")
	qso := model.QSO{
		Band:          model.Band80m,
		Mode:          model.ModeCW,
		Callsign:      dl1abc,
		Time:          clock.Now(),
		TheirReport:   model.RST("559"),
		TheirNumber:   12,
		TheirExchange: []string{"559", "012", "A01"},
		MyReport:      model.RST("579"),
		MyNumber:      34,
		MyExchange:    []string{"579", "034", "B36"},
	}
	changedQSO := qso
	changedQSO.Callsign = dl2abc
	changedQSO.TheirExchange = []string{"559", "012", "B02"}

	controller.QSOSelected(qso)
	controller.SetActiveField(model.CallsignField)
	controller.Enter("DL2ABC")
	controller.SetActiveField(model.TheirExchangeField(3))
	controller.Enter("B02")

	log.Activate()
	log.On("UpdateQSO", changedQSO).Once()
	log.On("LastExchange").Return([]string{"599", "001", ""}).Maybe()
	log.On("NextQSONumber").Return(model.QSONumber(35))
	controller.EnterPressed()

	log.AssertExpectations(t)
}

// Helpers

func setupEntryTest() (model.Clock, *mocked.Log, *mocked.QSOList, *mocked.EntryView, *Controller, *testSettings) {
	now := time.Date(2006, time.January, 2, 15, 4, 5, 6, time.UTC)
	clock := clock.Static(now)
	log := new(mocked.Log)
	qsoList := new(mocked.QSOList)
	view := new(mocked.EntryView)
	view.On("SetSerialClaim", mock.Anything, mock.Anything, mock.Anything).Maybe()
	settings := &testSettings{myCall: "DL0ABC"}
	controller := NewController(settings, clock, log, qsoList, new(nullBandmap), testRunSync, testParser)
	vfo := &testVFO{controller}
	controller.SetVFO(model.VFO1, vfo)
	controller.SetView(view)
	controller.SetESMEnabled(false)
	controller.updateExchangeFields(settings.Contest())

	return clock, log, qsoList, view, controller, settings
}

func setupEntryTestWithClassicExchangeFields() (model.Clock, *mocked.Log, *mocked.QSOList, *mocked.EntryView, *Controller, *testSettings) {
	now := time.Date(2006, time.January, 2, 15, 4, 5, 6, time.UTC)
	clock := clock.Static(now)
	log := new(mocked.Log)
	qsoList := new(mocked.QSOList)
	view := new(mocked.EntryView)
	view.On("SetSerialClaim", mock.Anything, mock.Anything, mock.Anything).Maybe()
	exchangeFields := []conval.ExchangeField{{conval.RSTProperty}, {conval.SerialNumberProperty}, {conval.GenericTextProperty}}
	settings := &testSettings{myCall: "DL0ABC", exchangeFields: exchangeFields, exchangeValues: []string{"599", "", ""}, generateSerialExchange: true}
	controller := NewController(settings, clock, log, qsoList, new(nullBandmap), testRunSync, testParser)
	vfo := &testVFO{controller}
	controller.SetVFO(model.VFO1, vfo)
	controller.SetView(view)
	controller.SetESMEnabled(false)
	controller.updateExchangeFields(settings.Contest())

	return clock, log, qsoList, view, controller, settings
}

func setupEntryTestWithExchangeFields(exchangeFieldCount int) (model.Clock, *mocked.Log, *mocked.QSOList, *mocked.EntryView, *Controller, *testSettings) {
	now := time.Date(2006, time.January, 2, 15, 4, 5, 6, time.UTC)
	clock := clock.Static(now)
	log := new(mocked.Log)
	qsoList := new(mocked.QSOList)
	view := new(mocked.EntryView)
	view.On("SetSerialClaim", mock.Anything, mock.Anything, mock.Anything).Maybe()
	exchangeFields := make([]conval.ExchangeField, exchangeFieldCount)
	exchangeValues := make([]string, exchangeFieldCount)
	for i := range exchangeFields {
		exchangeFields[i] = conval.ExchangeField{conval.GenericTextProperty}
	}
	settings := &testSettings{myCall: "DL0ABC", exchangeFields: exchangeFields, exchangeValues: exchangeValues}
	controller := NewController(settings, clock, log, qsoList, new(nullBandmap), testRunSync, testParser)
	vfo := &testVFO{controller}
	controller.SetVFO(model.VFO1, vfo)
	controller.SetView(view)
	controller.SetESMEnabled(false)
	controller.updateExchangeFields(settings.Contest())

	return clock, log, qsoList, view, controller, settings
}

func assertQSOInput(t *testing.T, qso model.QSO, controller *Controller) {
	assert.Equal(t, qso.Callsign.String(), controller.input[controller.focusedVFO].callsign, "callsign")
	assert.Equal(t, qso.TheirReport.String(), controller.input[controller.focusedVFO].theirReport, "their report")
	assert.Equal(t, qso.TheirNumber.String(), controller.input[controller.focusedVFO].theirNumber, "their number")
	assert.Equal(t, qso.TheirExchange, controller.input[controller.focusedVFO].theirExchange, "their exchange")
	assert.Equal(t, qso.MyReport.String(), controller.myReport, "my report")
	assert.Equal(t, qso.MyNumber.String(), controller.myNumber, "my number")
	assert.Equal(t, qso.MyExchange, controller.myExchange, "my exchange")
	assert.Equal(t, qso.Band.String(), controller.input[controller.focusedVFO].band, "input band")
	assert.Equal(t, qso.Band, controller.selectedBand[controller.focusedVFO], "selected band")
	assert.Equal(t, qso.Mode.String(), controller.input[controller.focusedVFO].mode, "input mode")
	assert.Equal(t, qso.Mode, controller.selectedMode[controller.focusedVFO], "selected mode")
}

type testSettings struct {
	myCall                 string
	exchangeFields         []conval.ExchangeField
	exchangeValues         []string
	generateSerialExchange bool
}

func (s *testSettings) Station() model.Station {
	return model.Station{
		Callsign: model.MustParseCallsign(s.myCall),
	}
}

func (s *testSettings) Contest() model.Contest {
	result := model.Contest{
		Definition:             fieldDefinition(s.exchangeFields...),
		GenerateSerialExchange: s.generateSerialExchange,
		ExchangeValues:         s.exchangeValues,
	}
	result.UpdateExchangeFields()
	return result
}

func testIgnoreAsync(f func()) {}

func testRunSync(f func()) { f() }

func fieldDefinition(fields ...conval.ExchangeField) *conval.Definition {
	return &conval.Definition{
		Exchange: []conval.ExchangeDefinition{
			{
				Fields: fields,
			},
		},
	}
}

type testVFO struct{ controller *Controller }

func (v *testVFO) Name() string { return "TESTVFO" }
func (v *testVFO) Notify(any)   {}
func (v *testVFO) Active() bool { return false }
func (v *testVFO) Refresh() {
	v.controller.VFOFrequencyChanged(model.VFO1, 1810000)
	v.controller.VFOBandChanged(model.VFO1, model.Band160m)
	v.controller.VFOModeChanged(model.VFO1, model.ModeCW)
}
func (v *testVFO) SetFrequency(model.Frequency)                                            {}
func (v *testVFO) ShiftFrequency(model.Frequency)                                          {}
func (v *testVFO) SetBand(model.Band)                                                      {}
func (v *testVFO) SetMode(model.Mode)                                                      {}
func (v *testVFO) IncrementalTuningActive(model.IncrementalTuningKind) bool                { return false }
func (v *testVFO) SetIncrementalTuningActive(model.IncrementalTuningKind, bool)            {}
func (v *testVFO) SetIncrementalTuning(model.IncrementalTuningKind, bool, model.Frequency) {}
func (v *testVFO) ShiftIncrementalTuning(model.IncrementalTuningKind, model.Frequency)     {}
func (v *testVFO) ToggleAvailableIncrementalTuning()                                       {}
func (v *testVFO) ShiftAvailableIncrementalTuning(model.Frequency)                         {}
