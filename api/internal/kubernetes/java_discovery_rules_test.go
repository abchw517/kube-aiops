package kubernetes

import "testing"

func TestJavaDiscoveryAnnotationAndPublishedRules(t *testing.T) {
	input := javaDiscoveryInput{
		annotations: map[string]string{javaRuntimeContainersAnnotation: "true", defaultContainerAnnotation: "app"},
		names:       []string{"app", "sidecar"}, name: "app", image: "registry/example",
	}
	rules := DefaultJavaRules()
	if err := rules.Validate(); err != nil {
		t.Fatal(err)
	}
	if result := defaultJavaEvaluation(input); result.Detection != "annotation" {
		t.Fatalf("default annotation: %+v", result)
	}
	if result := rules.evaluate(input); result.Rule != "Java 应用注解" {
		t.Fatalf("published annotation: %+v", result)
	}
	input.name = "sidecar"
	input.image = "temurin:21"
	if result := rules.evaluate(input); result.Status != "excluded" {
		t.Fatalf("sidecar: %+v", result)
	}
	delete(input.annotations, defaultContainerAnnotation)
	if result := rules.evaluate(input); result.Status != "unresolved" {
		t.Fatalf("ambiguous target: %+v", result)
	}
	input.annotations[javaRuntimeContainersAnnotation] = "app"
	input.name = "app"
	input.labels = map[string]string{"language_type": "java"}
	if result := rules.evaluate(input); result.Detection != "label" {
		t.Fatalf("named target: %+v", result)
	}
	rules.Excluded = []string{"app"}
	if result := rules.evaluate(input); result.Status != "excluded" {
		t.Fatalf("explicit exclusion: %+v", result)
	}
}

func TestJavaDiscoveryFirstEnabledRuleWins(t *testing.T) {
	rules := DefaultJavaRules()
	input := javaDiscoveryInput{name: "app", names: []string{"app"}, image: "temurin:21", env: []string{"JAVA_HOME"}}
	if result := rules.evaluate(input); result.Detection != "image" {
		t.Fatal(result)
	}
	rules.Rules[2].Enabled = false
	if result := rules.evaluate(input); result.Detection != "environment-name" {
		t.Fatal(result)
	}
	rules.Rules = []JavaRule{}
	if result := rules.evaluate(input); result.Status != "unmatched" {
		t.Fatal(result)
	}
}

func TestJavaDiscoveryPodLabelWithBusinessIdentity(t *testing.T) {
	input := javaDiscoveryInput{
		labels: map[string]string{"language_type": "java", "app.kubernetes.io/name": "orders"},
		names:  []string{"mesh", "orders"}, name: "orders",
	}
	rules := DefaultJavaRules()
	for _, evaluate := range []func(javaDiscoveryInput) JavaRuleResult{defaultJavaEvaluation, rules.evaluate} {
		if result := evaluate(input); result.Status != "candidate" || result.Detection != "label" {
			t.Fatalf("business: %+v", result)
		}
		sidecar := input
		sidecar.name = "mesh"
		sidecar.image = "temurin:21"
		if result := evaluate(sidecar); result.Status != "excluded" {
			t.Fatalf("sidecar: %+v", result)
		}
	}
	delete(input.labels, "app.kubernetes.io/name")
	if result := rules.evaluate(input); result.Status != "unresolved" || result.Rule != "应用语言标签" {
		t.Fatalf("expected matched label with unresolved target: %+v", result)
	}
}

func TestValidJavaPodLabel(t *testing.T) {
	for _, label := range []string{"language_type=java", "app.kubernetes.io/name=orders", "my-label="} {
		if !ValidJavaPodLabel(label) {
			t.Errorf("rejected %q", label)
		}
	}
	for _, label := range []string{"language_type!=java", "language_type=java,app=orders", "app in (orders)", "bad key=java"} {
		if ValidJavaPodLabel(label) {
			t.Errorf("allowed %q", label)
		}
	}
}
