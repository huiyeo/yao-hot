package domain

import "testing"

func TestReadyRequiresAllFields(t *testing.T) {
	cases := []struct {
		name           string
		cfg            ModelStepConfig
		wantReady      bool
		wantIncomplete bool
	}{
		{
			name:      "启用且三项齐全",
			cfg:       ModelStepConfig{Enabled: true, BaseURL: "https://x/v1", Model: "m", APIKey: "sk-1"},
			wantReady: true, wantIncomplete: false,
		},
		{
			name:      "启用缺 base_url",
			cfg:       ModelStepConfig{Enabled: true, Model: "m", APIKey: "sk-1"},
			wantReady: false, wantIncomplete: true,
		},
		{
			name:      "启用缺 model",
			cfg:       ModelStepConfig{Enabled: true, BaseURL: "https://x/v1", APIKey: "sk-1"},
			wantReady: false, wantIncomplete: true,
		},
		{
			name:      "启用缺 api_key",
			cfg:       ModelStepConfig{Enabled: true, BaseURL: "https://x/v1", Model: "m"},
			wantReady: false, wantIncomplete: true,
		},
		{
			name:      "未启用缺全部",
			cfg:       ModelStepConfig{Enabled: false},
			wantReady: false, wantIncomplete: false,
		},
	}
	for _, c := range cases {
		if got := c.cfg.Ready(); got != c.wantReady {
			t.Errorf("%s: Ready=%v want %v", c.name, got, c.wantReady)
		}
		if got := c.cfg.Incomplete(); got != c.wantIncomplete {
			t.Errorf("%s: Incomplete=%v want %v", c.name, got, c.wantIncomplete)
		}
	}
}
