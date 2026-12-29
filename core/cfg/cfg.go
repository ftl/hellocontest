package cfg

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ftl/hamradio/cfg"
	"github.com/pkg/errors"

	"github.com/ftl/hellocontest/core/model"
	"github.com/ftl/hellocontest/core/pb"
)

const Filename = "hellocontest.json"
const DefaultSpotLifetime = 10 * time.Minute

var Default = &Data{
	LogDirectory: "$HOME/",
	HamDXMapPort: 17300,
	Station: &pb.Station{
		Callsign: "DL0ABC",
		Operator: "DL1ABC",
		Locator:  "AA00xx",
		Bandplan: model.DefaultBandplanID.String(),
	},
	Contest: &pb.Contest{
		Name:       "Default",
		QsosGoal:   48,
		PointsGoal: 60,
		MultisGoal: 12,
	},
	Radios: []model.Radio{
		{
			Name:    "Hamlib Radio",
			Type:    "hamlib",
			Address: "localhost:4532",
			Keyer:   "local cwdaemon",
		},
		{
			Name:    "TCI Radio",
			Type:    "tci",
			Address: "localhost:40001",
			Keyer:   "radio",
			Options: map[string]string{
				"trx": "0",
			},
		},
	},
	Keyers: []model.Keyer{
		{
			Name:    "Local CWDaemon",
			Type:    "cwdaemon",
			Address: "localhost:6789",
		},
	},
	KeyerSettings: model.KeyerSettings{
		WPM:                   25,
		Preset:                "Default",
		ParrotIntervalSeconds: 10,
	},
	KeyerPresets: []model.KeyerPreset{
		{
			Name: "Default",
			SPMacros: []string{
				"{{.MyCall}}",
				"rr {{.MyReport}} {{.MyNumber}} {{.MyXchange}}",
				"tu gl",
				"nr {{.MyNumber}} {{.MyXchange}} {{.MyNumber}} {{.MyXchange}}",
			},
			SPLabels: []string{"MyCall", "R Exch", "TU GL", "Exch AGN"},
			RunMacros: []string{
				"cq {{.MyCall}} {{.MyCall}} test",
				"{{.TheirCall}} {{.MyReport}} {{.MyNumber}} {{.MyXchange}}",
				"tu {{.MyCall}} test",
				"{{.TheirCall}} tu",
			},
			RunLabels: []string{"CQ", "Exch", "TU QRZ?", "TU"},
		},
		{
			Name: "Gen. Serial",
			SPMacros: []string{
				"{{.MyCall}}",
				"rr {{.MyReport}} {{.MyNumber}}",
				"tu gl",
				"nr {{.MyNumber}} {{.MyNumber}}",
			},
			SPLabels: []string{"MyCall", "R Exch", "TU GL", "Exch AGN"},
			RunMacros: []string{
				"cq {{.MyCall}} {{.MyCall}} test",
				"{{.TheirCall}} {{.MyReport}} {{.MyNumber}}",
				"tu  {{.MyCall}} test",
				"{{.TheirCall}} tu",
			},
			RunLabels: []string{"CQ", "Exch", "TU QRZ?", "TU"},
		},
		{
			Name: "Gen. Text",
			SPMacros: []string{
				"{{.MyCall}}",
				"rr {{.MyReport}} {{.MyXchange}}",
				"tu gl",
				"nr {{.MyXchange}} {{.MyXchange}}",
			},
			SPLabels: []string{"MyCall", "R Exch", "TU GL", "Exch AGN"},
			RunMacros: []string{
				"cq {{.MyCall}} {{.MyCall}} test",
				"{{.TheirCall}} {{.MyReport}} {{.MyXchange}}",
				"tu  {{.MyCall}} test",
				"{{.TheirCall}} tu",
			},
			RunLabels: []string{"CQ", "Exch", "TU QRZ?", "TU"},
		},
		{
			Name: "CQ-WW-CW",
			SPMacros: []string{
				"{{.MyCall}}",
				"rr {{.MyReport}} {{index .MyExchanges 1 | cut}}",
				"tu gl",
				"nr {{index .MyExchanges 1 | cut}} {{index .MyExchanges 1 | cut}}",
			},
			SPLabels: []string{"MyCall", "R Exch", "TU GL", "Exch AGN"},
			RunMacros: []string{
				"cq {{.MyCall}} {{.MyCall}} test",
				"{{.TheirCall}} {{.MyReport}} {{index .MyExchanges 1 | cut}}",
				"tu  {{.MyCall}} test",
				"{{.TheirCall}} tu",
			},
			RunLabels: []string{"CQ", "Exch", "TU QRZ?", "TU"},
		},
	},
	Keybindings: map[string]string{
		"file.new":                        "",
		"file.open":                       "Ctrl+O",
		"file.save_as":                    "",
		"file.export_summary":             "",
		"file.export_cabrillo":            "",
		"file.export_adif":                "",
		"file.export_csv":                 "",
		"file.export_callhistory":         "",
		"file.open_rules":                 "",
		"file.open_upload":                "",
		"file.settings":                   "Ctrl+.",
		"file.config_file":                "Ctrl+Shift+.",
		"file.quit":                       "Ctrl+Q",
		"entry.clear":                     "",
		"entry.goto_entry_field":          "Ctrl+E",
		"entry.edit_last_qso":             "Ctrl+L",
		"entry.refresh_prediction":        "Ctrl+P",
		"entry.select_best_match":         "Alt+Return",
		"entry.log_qso":                   "Ctrl+Return",
		"entry.start_parrot":              "Ctrl+F1",
		"entry.enable_esm":                "Ctrl+Shift+M",
		"entry.next_esm_step":             "",
		"entry.workmode_sp":               "Ctrl+S",
		"entry.workmode_run":              "Ctrl+R",
		"entry.offer_qtc":                 "F5",
		"entry.request_qtc":               "F6",
		"entry.toggle_focused_vfo":        "F8",
		"entry.focus_vfo1":                "F9",
		"entry.focus_vfo2":                "F10",
		"radio.incremental_tuning_toggle": "Ctrl+Shift+X",
		"radio.incremental_tuning_up":     "Alt+Shift+Up",
		"radio.incremental_tuning_down":   "Alt+Shift+Down",
		"radio.xit_active":                "",
		"radio.xit_up":                    "",
		"radio.xit_down":                  "",
		"radio.rit_active":                "",
		"radio.rit_up":                    "",
		"radio.rit_down":                  "",
		"radio.frequency_up":              "Alt+Up",
		"radio.frequency_down":            "Alt+Down",
		"radio.dial_active":               "",
		"bandmap.mark":                    "Ctrl+M",
		"bandmap.delete_marker":           "Ctrl+Shift+D",
		"bandmap.ignore_spot":             "Ctrl+I",
		"bandmap.restore_spot":            "Ctrl+Shift+I",
		"bandmap.goto_highest_value_spot": "Ctrl+Shift+N",
		"bandmap.goto_nearest_spot":       "Ctrl+N",
		"bandmap.goto_next_spot_up":       "Ctrl+Up",
		"bandmap.goto_next_spot_down":     "Ctrl+Down",
		"bandmap.goto_cq_frequency":       "Ctrl+Shift+C",
		"bandmap.send_spots_to_tci":       "",
		"window.show_qsos":                "",
		"window.show_qtcs":                "",
		"window.show_score_graph":         "",
		"window.show_score_table":         "",
		"window.show_rate":                "",
		"window.show_spots":               "",
		"window.show_band_matrix":         "",
		"window.show_clock":               "",
		"help.wiki":                       "",
		"help.sponsors":                   "",
		"help.about":                      "",
		"keyer.send_macro_1":              "F1",
		"keyer.send_macro_2":              "F2",
		"keyer.send_macro_3":              "F3",
		"keyer.send_macro_4":              "F4",
		"keyer.speed_up":                  "Ctrl+Alt+Up",
		"keyer.speed_down":                "Ctrl+Alt+Down",
	},
	SpotLifetime: "10m",
	SpotSources: []model.SpotSource{
		{
			Name:        "SDRainer",
			HostAddress: "localhost:35369",
			Type:        model.SkimmerSpot,
			Protocol:    model.SDRainerProtocol,
		},
		{
			Name:        "Skimmer",
			Username:    "dl0abc",
			HostAddress: "localhost:7373",
			Type:        model.SkimmerSpot,
		},
		{
			Name:        "W3LPL",
			Username:    "dl0abc",
			HostAddress: "w3lpl.net:7373",
			Type:        model.RBNSpot,
			Filter:      model.OwnContinentSpotsOnly,
		},
	},
	RemoteServer: model.RemoteServerSettings{
		Enabled: false,
		Port:    8383,
	},
}

// Load loads the configuration from the default location (see github.com/ftl/cfg/LoadJSON()).
func Load() (*LoadedConfiguration, error) {
	if !cfg.Exists("", Filename) {
		cfg.PrepareDirectory("")
		err := cfg.SaveJSON("", Filename, Default)
		if err != nil {
			return nil, err
		}
	}

	var data Data
	err := cfg.LoadJSON("", Filename, &data)
	if err != nil {
		return nil, err
	}

	for i, radio := range data.Radios {
		radio.Type = model.RadioType(normalizeName(string(radio.Type)))
		data.Radios[i] = radio
	}
	for i, keyer := range data.Keyers {
		keyer.Type = model.KeyerType(normalizeName(string(keyer.Type)))
		data.Keyers[i] = keyer
	}

	return &LoadedConfiguration{
		data: &data,
	}, nil
}

func normalizeName(name string) string {
	return strings.TrimSpace(strings.ToLower(name))
}

// Directory returns the configuration directory. It panics if the directory could not be determined.
func Directory() string {
	dir, err := cfg.Directory("")
	if err != nil {
		panic(errors.Wrap(err, "cannot determine configuration directory"))
	}
	return dir
}

func AbsoluteFilename() string {
	return filepath.Join(Directory(), Filename)
}

type Data struct {
	LogDirectory  string                     `json:"log_directory"`
	HamDXMapPort  int                        `json:"ham_dx_map_port"`
	Station       *pb.Station                `json:"station"`
	Contest       *pb.Contest                `json:"contest"`
	Radios        []model.Radio              `json:"radios"`
	Keyers        []model.Keyer              `json:"keyers"`
	KeyerSettings model.KeyerSettings        `json:"keyer_settings"`
	KeyerPresets  []model.KeyerPreset        `json:"keyer_presets"`
	SpotLifetime  string                     `json:"spot_lifetime"`
	SpotSources   []model.SpotSource         `json:"spot_sources"`
	Keybindings   map[string]string          `json:"keybindings"`
	RemoteServer  model.RemoteServerSettings `json:"remote_server"`
}

type LoadedConfiguration struct {
	data *Data
}

func (c *LoadedConfiguration) LogDirectory() string {
	return os.ExpandEnv(c.data.LogDirectory)
}

func (c *LoadedConfiguration) HamDXMapPort() int {
	return c.data.HamDXMapPort
}

func (c *LoadedConfiguration) Station(parser model.CallsignParser) model.Station {
	result, err := pb.ToStation(c.data.Station, parser)
	if err != nil {
		log.Printf("Cannot parse default station settings: %v", err)
		return model.Station{}
	}
	return result
}

func (c *LoadedConfiguration) Contest() model.Contest {
	result, _ := pb.ToContest(c.data.Contest)
	return result
}

func (c *LoadedConfiguration) Radios() []model.Radio {
	return c.data.Radios
}

func (c *LoadedConfiguration) Keyers() []model.Keyer {
	return c.data.Keyers
}

func (c *LoadedConfiguration) KeyerSettings() model.KeyerSettings {
	return c.data.KeyerSettings
}

func (c *LoadedConfiguration) KeyerPresets() []model.KeyerPreset {
	return c.data.KeyerPresets
}

func (c *LoadedConfiguration) SpotLifetime() time.Duration {
	result, err := time.ParseDuration(c.data.SpotLifetime)
	if err != nil {
		log.Printf("cannot parse spot lifetime: %v", err)
		return DefaultSpotLifetime
	}
	return result
}

func (c *LoadedConfiguration) SpotSources() []model.SpotSource {
	return c.data.SpotSources
}

func (c *LoadedConfiguration) Keybindings() map[string]string {
	if c.data.Keybindings == nil {
		return map[string]string{}
	}
	return c.data.Keybindings
}

func (c *LoadedConfiguration) RemoteServerSettings() model.RemoteServerSettings {
	return c.data.RemoteServer
}
