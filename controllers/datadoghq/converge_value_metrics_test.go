// Unless explicitly stated otherwise all files in this repository are licensed
// under the Apache License Version 2.0.
// This product includes software developed at Datadog (https://www.datadoghq.com/).
// Copyright 2016-present Datadog, Inc.

package datadoghq

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/event"

	"github.com/DataDog/watermarkpodautoscaler/apis/datadoghq/v1alpha1"
)

func TestSetConvergeValueMetrics(t *testing.T) {
	tests := []struct {
		name             string
		spec, controller v1alpha1.ConvergeTowardsWatermarkType
		recommender      bool
		wantEffective    string
		wantSpec         string
	}{
		{name: "nothing set", wantEffective: "not_set", wantSpec: "not_set"},
		{name: "controller default", controller: v1alpha1.ConvergeUpwards, wantEffective: "highwatermark", wantSpec: "not_set"},
		{name: "spec wins", spec: v1alpha1.ConvergeDisabled, controller: v1alpha1.ConvergeUpwards, wantEffective: "disabled", wantSpec: "disabled"},
		{name: "recommender ignores the default", controller: v1alpha1.ConvergeUpwards, recommender: true, wantEffective: "not_set", wantSpec: "not_set"},
		{name: "recommender with a spec value", spec: v1alpha1.ConvergeDownwards, controller: v1alpha1.ConvergeUpwards, recommender: true, wantEffective: "lowwatermark", wantSpec: "lowwatermark"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wpa := newConvergeWPA("set-converge-value", tt.spec, tt.controller, tt.recommender)
			t.Cleanup(func() { cleanupConvergeValueMetrics(wpa) })

			effective, _ := effectiveConvergeTowardsWatermark(wpa)
			setConvergeValueMetrics(wpa, effective)

			for _, mode := range v1alpha1.ConvergeTowardsWatermarkValues {
				labels := getPromBaseLabels(wpa)
				labels[convergeValuePromLabel] = mode.MetricValue()

				wantEffective := boolToFloat64(mode.MetricValue() == tt.wantEffective)
				assert.InDelta(t, wantEffective, getGaugeVal(t, convergeTowardsWatermark.With(labels)), 0, "effective %s", mode.MetricValue())

				wantSpec := boolToFloat64(mode.MetricValue() == tt.wantSpec)
				assert.InDelta(t, wantSpec, getGaugeVal(t, convergeTowardsWatermarkSpec.With(labels)), 0, "spec %s", mode.MetricValue())
			}
		})
	}
}

func TestConvergeValueMetricFollowsTheValue(t *testing.T) {
	wpa := newConvergeWPA("converge-value-change", v1alpha1.ConvergeUpwards, "", false)
	effective, _ := effectiveConvergeTowardsWatermark(wpa)
	setConvergeValueMetrics(wpa, effective)

	// the owner changes the spec value: the previous value series must not stay at 1.
	wpa.Spec.ConvergeTowardsWatermark = v1alpha1.ConvergeDownwards
	effective, _ = effectiveConvergeTowardsWatermark(wpa)
	setConvergeValueMetrics(wpa, effective)

	high := getPromBaseLabels(wpa)
	high[convergeValuePromLabel] = v1alpha1.ConvergeUpwards.MetricValue()
	low := getPromBaseLabels(wpa)
	low[convergeValuePromLabel] = v1alpha1.ConvergeDownwards.MetricValue()

	assert.InDelta(t, 0, getGaugeVal(t, convergeTowardsWatermark.With(high)), 0, "the previous value is reset")
	assert.InDelta(t, 1, getGaugeVal(t, convergeTowardsWatermark.With(low)), 0)
	assert.InDelta(t, 1, getGaugeVal(t, convergeTowardsWatermarkSpec.With(low)), 0)

	// a deleted WPA removes every value series.
	cleanupConvergeValueMetrics(wpa)
	for _, mode := range v1alpha1.ConvergeTowardsWatermarkValues {
		labels := getPromBaseLabels(wpa)
		labels[convergeValuePromLabel] = mode.MetricValue()
		assert.False(t, convergeTowardsWatermark.Delete(labels), "effective %s should have been deleted", mode.MetricValue())
		assert.False(t, convergeTowardsWatermarkSpec.Delete(labels), "spec %s should have been deleted", mode.MetricValue())
	}
}

func TestUpdatePredicateTargetChangeDropsConvergeValueSeries(t *testing.T) {
	oldWPA := newConvergeWPA("value-target-change", v1alpha1.ConvergeUpwards, "", false)
	effective, _ := effectiveConvergeTowardsWatermark(oldWPA)
	setConvergeValueMetrics(oldWPA, effective)

	newWPA := oldWPA.DeepCopy()
	newWPA.Spec.ScaleTargetRef.Name = "other-target"
	t.Cleanup(func() { cleanupConvergeValueMetrics(newWPA) })

	require.True(t, updatePredicate(event.UpdateEvent{ObjectOld: oldWPA, ObjectNew: newWPA}))
	for _, mode := range v1alpha1.ConvergeTowardsWatermarkValues {
		labels := getPromBaseLabels(oldWPA)
		labels[convergeValuePromLabel] = mode.MetricValue()
		assert.False(t, convergeTowardsWatermark.Delete(labels), "the series of the old target should have been deleted: %s", mode.MetricValue())
		assert.False(t, convergeTowardsWatermarkSpec.Delete(labels), "the spec series of the old target should have been deleted: %s", mode.MetricValue())
	}
}
