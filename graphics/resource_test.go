package graphics

import "testing"

func TestResourceUsage(t *testing.T) {
	usage := ResourceUsageGPU
	if usage.Has(ResourceUsageCPU) || !usage.Has(ResourceUsageGPU) {
		t.Fatalf("unexpected resource usage %b", usage)
	}
	if !ResourceUsageDefault.Has(ResourceUsageCPU | ResourceUsageGPU) {
		t.Fatal("default resource usage must retain CPU and GPU data")
	}
}
