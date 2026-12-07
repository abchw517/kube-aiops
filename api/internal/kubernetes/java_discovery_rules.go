package kubernetes

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

type JavaCondition struct {
	Field    string   `json:"field"`
	Operator string   `json:"operator"`
	Key      string   `json:"key,omitempty"`
	Values   []string `json:"values,omitempty"`
}

type JavaRule struct {
	Name       string          `json:"name"`
	Enabled    bool            `json:"enabled"`
	Any        bool            `json:"any"`
	Conditions []JavaCondition `json:"conditions"`
}

type JavaRules struct {
	Rules    []JavaRule `json:"rules"`
	Business []string   `json:"business"`
	Excluded []string   `json:"excluded"`
}

func DefaultJavaRules() JavaRules {
	return JavaRules{Rules: []JavaRule{
		{"应用语言标签", true, false, []JavaCondition{{"label", "equals", "language_type", []string{"java"}}}},
		{"Java 应用注解", true, false, []JavaCondition{{"annotation", "equals", javaRuntimeContainersAnnotation, []string{"true"}}}},
		{"Java 镜像特征", true, false, []JavaCondition{{"image", "contains", "", slices.Clone(javaRuntimeImageHints)}}},
		{"Java 启动命令", true, false, []JavaCondition{{"command", "equals", "", []string{"java", "javaw"}}}},
		{"JVM 环境变量名", true, false, []JavaCondition{{"env", "equals", "", []string{"JAVA_HOME", "JRE_HOME", "JAVA_TOOL_OPTIONS", "JDK_JAVA_OPTIONS"}}}},
	}, Business: []string{}, Excluded: []string{}}
}

var javaRuleOperators = map[string][]string{
	"label": {"equals", "exists"}, "annotation": {"equals", "exists"}, "name": {"equals", "prefix"},
	"image": {"equals", "contains", "prefix"}, "command": {"equals"}, "env": {"equals"},
}

func (rules JavaRules) Validate() error {
	if rules.Rules == nil || len(rules.Rules) > 50 || len(rules.Business) > 50 || len(rules.Excluded) > 50 {
		return fmt.Errorf("每个范围最多保存 50 条规则和各 50 个容器名")
	}
	for _, name := range append(slices.Clone(rules.Business), rules.Excluded...) {
		if !kubernetesDNSLabel.MatchString(name) {
			return fmt.Errorf("容器名单需要有效的完整名称")
		}
	}
	for _, name := range rules.Business {
		if slices.Contains(rules.Excluded, name) {
			return fmt.Errorf("容器名不可同时纳入与排除")
		}
	}
	names := map[string]bool{}
	for _, rule := range rules.Rules {
		name := strings.TrimSpace(rule.Name)
		if name == "" || len(name) > 180 || names[name] || len(rule.Conditions) == 0 || len(rule.Conditions) > 8 {
			return fmt.Errorf("规则需要唯一名称和 1–8 个条件")
		}
		names[name] = true
		for _, condition := range rule.Conditions {
			keyed := condition.Field == "label" || condition.Field == "annotation"
			if !slices.Contains(javaRuleOperators[condition.Field], condition.Operator) ||
				keyed != (condition.Key != "") || len(condition.Key) > 253 ||
				(condition.Operator == "exists" && len(condition.Values) != 0) ||
				(condition.Operator != "exists" && (len(condition.Values) == 0 || len(condition.Values) > 16)) {
				return fmt.Errorf("规则字段、运算符或取值数量无效")
			}
			for _, value := range condition.Values {
				if strings.TrimSpace(value) == "" || len(value) > 256 {
					return fmt.Errorf("每项匹配值需要 1–256 字节")
				}
			}
		}
	}
	return nil
}

type javaDiscoveryInput struct {
	labels, annotations map[string]string
	names               []string
	name, image         string
	command, args, env  []string
}

type JavaRuleResult struct {
	Status    string `json:"status"`
	Rule      string `json:"rule,omitempty"`
	Detection string `json:"-"`
}

func (rules JavaRules) evaluate(input javaDiscoveryInput) JavaRuleResult {
	if slices.Contains(rules.Excluded, input.name) {
		return JavaRuleResult{Status: "excluded"}
	}
	result := rules.match(input)
	names := slices.DeleteFunc(slices.Clone(input.names), func(n string) bool { return slices.Contains(rules.Excluded, n) })
	selected := javaBusinessTargets(input, names, rules.Business)
	if selected[input.name] {
		return result
	}
	if slices.ContainsFunc(names, func(n string) bool { return selected[n] }) {
		return JavaRuleResult{Status: "excluded"}
	}
	return JavaRuleResult{Status: "unresolved", Rule: result.Rule}
}

func javaBusinessTargets(input javaDiscoveryInput, names, business []string) map[string]bool {
	if explicit := javaRuntimeLabeledContainers(input.annotations); explicit != nil {
		return explicit
	}
	selected := map[string]bool{}
	if len(names) == 1 {
		selected[names[0]] = true
		return selected
	}
	if len(business) > 0 {
		for _, name := range business {
			selected[name] = true
		}
		return selected
	}
	// A Pod language label does not identify its business container. A workload
	// name label can do so only when it actually names a regular container.
	for _, key := range []string{"app.kubernetes.io/name", "app"} {
		if name := input.labels[key]; slices.Contains(names, name) {
			selected[name] = true
			break
		}
	}
	return selected
}

func (rules JavaRules) match(input javaDiscoveryInput) JavaRuleResult {
	for _, rule := range rules.Rules {
		if !rule.Enabled {
			continue
		}
		matched := !rule.Any
		for _, condition := range rule.Conditions {
			yes := condition.matches(input)
			if yes == rule.Any {
				matched = yes
				break
			}
		}
		if matched {
			detection := "custom"
			if len(rule.Conditions) == 1 {
				switch rule.Conditions[0].Field {
				case "label", "image", "command", "annotation":
					detection = rule.Conditions[0].Field
				case "env":
					detection = "environment-name"
				}
			}
			return JavaRuleResult{Status: "candidate", Rule: rule.Name, Detection: detection}
		}
	}
	return JavaRuleResult{Status: "unmatched"}
}

func (c JavaCondition) matches(input javaDiscoveryInput) bool {
	var actual []string
	switch c.Field {
	case "label", "annotation":
		values := input.labels
		if c.Field == "annotation" {
			values = input.annotations
		}
		val, has := values[c.Key]
		if c.Operator == "exists" {
			return has
		}
		if has {
			actual = []string{val}
		}
	case "name":
		actual = []string{input.name}
	case "image":
		actual = []string{strings.ToLower(input.image)}
	case "env":
		actual = input.env
	case "command":
		for _, item := range append(slices.Clone(input.command), input.args...) {
			base := strings.TrimSpace(item)
			if index := strings.LastIndexByte(base, '/'); index >= 0 {
				base = base[index+1:]
			}
			actual = append(actual, strings.ToLower(base))
		}
	}
	for _, val := range actual {
		for _, expected := range c.Values {
			if c.Field == "image" || c.Field == "command" {
				expected = strings.ToLower(expected)
			}
			switch c.Operator {
			case "equals":
				if val == expected {
					return true
				}
			case "contains":
				if strings.Contains(val, expected) {
					return true
				}
			case "prefix":
				if strings.HasPrefix(val, expected) {
					return true
				}
			}
		}
	}
	return false
}

var podLabelPart = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9_.-]{0,61}[a-zA-Z0-9])?$`)

// ValidJavaPodLabel accepts one exact key=value predicate, not a selector expression.
func ValidJavaPodLabel(raw string) bool {
	key, value, ok := strings.Cut(raw, "=")
	if !ok || (value != "" && !podLabelPart.MatchString(value)) {
		return false
	}
	prefix, name, qualified := strings.Cut(key, "/")
	if !qualified {
		return podLabelPart.MatchString(key)
	}
	if len(prefix) > 253 || !podLabelPart.MatchString(name) {
		return false
	}
	for _, segment := range strings.Split(prefix, ".") {
		if !kubernetesDNSLabel.MatchString(segment) {
			return false
		}
	}
	return true
}

type JavaDiscoverySettings struct {
	PodLabel string
	Rules    *JavaRules
	Preview  *JavaRules
}
type javaDiscoveryKey struct{}

func WithJavaDiscoverySettings(ctx context.Context, settings JavaDiscoverySettings) context.Context {
	return context.WithValue(ctx, javaDiscoveryKey{}, settings)
}

type JavaPreviewRow struct {
	Pod       string         `json:"pod"`
	Container string         `json:"container"`
	Current   JavaRuleResult `json:"current"`
	Draft     JavaRuleResult `json:"draft"`
}

func defaultJavaEvaluation(input javaDiscoveryInput) JavaRuleResult {
	// Existing installations retain their unlabeled discovery behavior until a
	// policy is published. Explicit Java declarations always require target selection.
	if input.annotations[javaRuntimeContainersAnnotation] == "true" {
		return DefaultJavaRules().evaluate(input)
	}
	if input.labels["language_type"] == "java" {
		return DefaultJavaRules().evaluate(input)
	}

	if ok, reason := isJavaRuntimeCandidate(input.image, input.command, input.args, input.env); ok {
		return JavaRuleResult{Status: "candidate", Detection: reason}
	}
	return JavaRuleResult{Status: "unmatched"}
}
