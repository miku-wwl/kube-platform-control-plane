package controller

import "testing"

func TestClassStackInputsBindsOnlyOptedInCapacity(t *testing.T) {
	configured := map[string]string{"node_count": "kpcp:environment-node-count", "name": "fixture"}
	created := classStackInputs(configured, 1)
	updated := classStackInputs(configured, 2)
	if created["node_count"] != "1" || updated["node_count"] != "2" || updated["name"] != "fixture" ||
		configured["node_count"] != "kpcp:environment-node-count" {
		t.Fatal("capacity must bind to each desired stack without changing the immutable class")
	}
	legacy := map[string]string{"node_count": "4"}
	if classStackInputs(legacy, 1)["node_count"] != "4" || classStackInputs(nil, 1) != nil {
		t.Fatal("legacy modules must retain the original input contract")
	}
}
