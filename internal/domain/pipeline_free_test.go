package domain

import "testing"

func TestZeroPricedPaid(t *testing.T) {
	zero := ModelPriceCNY{}
	paid := ModelPriceCNY{CacheHitInputPer1M: 0.04, CacheMissInputPer1M: 2, OutputPer1M: 8}

	cases := []struct {
		name string
		cfg  ModelStepConfig
		want bool
	}{
		{"启用付费步骤零价未免费", ModelStepConfig{Step: ModelStepScore, Enabled: true, PeakPrice: zero}, true},
		{"启用付费步骤零价已标记免费", ModelStepConfig{Step: ModelStepScore, Enabled: true, FreeModel: true, PeakPrice: zero}, false},
		{"未启用的付费步骤零价", ModelStepConfig{Step: ModelStepScore, Enabled: false, PeakPrice: zero}, false},
		{"启用付费步骤有正价", ModelStepConfig{Step: ModelStepScore, Enabled: true, PeakPrice: paid}, false},
		{"非付费步骤零价未免费", ModelStepConfig{Step: ModelStepEmbedding, Enabled: true, PeakPrice: zero}, false},
	}
	for _, c := range cases {
		if got := c.cfg.ZeroPricedPaid(); got != c.want {
			t.Errorf("%s: ZeroPricedPaid=%v want %v", c.name, got, c.want)
		}
	}
}

func TestZeroPricedPaidStepLabels(t *testing.T) {
	configs := []ModelStepConfig{
		{Step: ModelStepPrescreen, Enabled: true},
		{Step: ModelStepScore, Enabled: true, FreeModel: true},
		{Step: ModelStepWrite, Enabled: true, PeakPrice: ModelPriceCNY{OutputPer1M: 8}},
		{Step: ModelStepEventGroup, Enabled: true},
		{Step: ModelStepEmbedding, Enabled: true},
	}
	labels := ZeroPricedPaidStepLabels(configs)
	want := []string{"预筛", "事件归组"}
	if len(labels) != len(want) {
		t.Fatalf("labels=%v want %v", labels, want)
	}
	for i := range want {
		if labels[i] != want[i] {
			t.Fatalf("labels=%v want %v", labels, want)
		}
	}
}
