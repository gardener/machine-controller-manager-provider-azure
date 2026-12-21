// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package helpers

import (
	"fmt"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/gardener/machine-controller-manager-provider-azure/pkg/azure/utils"
)

func TestKQLStringEscaper(t *testing.T) {
	table := []struct {
		description string
		input       string
		expected    string
	}{
		{
			description: "plain string is unchanged",
			input:       "my-resource-group",
			expected:    "my-resource-group",
		},
		{
			description: "single quote is escaped",
			input:       "rg'inject",
			expected:    `rg\'inject`,
		},
		{
			description: "backslash is escaped",
			input:       `rg\inject`,
			expected:    `rg\\inject`,
		},
		{
			description: "backslash followed by single quote is both escaped",
			input:       `rg\'inject`,
			expected:    `rg\\\'inject`,
		},
	}
	for _, entry := range table {
		t.Run(entry.description, func(t *testing.T) {
			g := NewWithT(t)
			g.Expect(kqlStringEscaper.Replace(entry.input)).To(Equal(entry.expected))
		})
	}
}

func TestPrepareQueryTemplateArgs(t *testing.T) {
	clusterKey := fmt.Sprintf("%s-shoot", utils.ClusterTagPrefix)
	roleKey := fmt.Sprintf("%s-node", utils.RoleTagPrefix)

	table := []struct {
		description   string
		resourceGroup string
		tags          map[string]string
		expectErr     bool
	}{
		{
			description:   "valid tags return three args",
			resourceGroup: "my-rg",
			tags:          map[string]string{clusterKey: "1", roleKey: "1", "unrelated": "v"},
			expectErr:     false,
		},
		{
			description:   "duplicate cluster key returns error",
			resourceGroup: "my-rg",
			tags:          map[string]string{clusterKey: "1", clusterKey + "-extra": "2", roleKey: "1"},
			expectErr:     true,
		},
		{
			description:   "duplicate role key returns error",
			resourceGroup: "my-rg",
			tags:          map[string]string{clusterKey: "1", roleKey: "1", roleKey + "-extra": "2"},
			expectErr:     true,
		},
		{
			description:   "missing cluster key returns error",
			resourceGroup: "my-rg",
			tags:          map[string]string{roleKey: "1"},
			expectErr:     true,
		},
		{
			description:   "missing role key returns error",
			resourceGroup: "my-rg",
			tags:          map[string]string{clusterKey: "1"},
			expectErr:     true,
		},
	}

	for _, entry := range table {
		t.Run(entry.description, func(t *testing.T) {
			g := NewWithT(t)
			args, err := prepareQueryTemplateArgs(entry.resourceGroup, entry.tags)
			if entry.expectErr {
				g.Expect(err).To(HaveOccurred())
				g.Expect(args).To(BeNil())
			} else {
				g.Expect(err).ToNot(HaveOccurred())
				g.Expect(args).To(HaveLen(3))
				g.Expect(args[0]).To(Equal(kqlStringEscaper.Replace(entry.resourceGroup)))
			}
		})
	}
}

func TestKQLInjectionPrevented(t *testing.T) {
	clusterKey := fmt.Sprintf("%s-shoot", utils.ClusterTagPrefix)
	roleKey := fmt.Sprintf("%s-node", utils.RoleTagPrefix)
	const benignRG = "my-rg"

	// Baseline: number of unescaped single quotes in a query built from benign inputs.
	// A successful injection shifts KQL string-literal boundaries and changes this count.
	benignArgs, err := prepareQueryTemplateArgs(benignRG, map[string]string{clusterKey: "1", roleKey: "1"})
	if err != nil {
		t.Fatalf("unexpected error preparing benign query args: %v", err)
	}
	expectedQuoteCount := countUnescapedSingleQuotes(fmt.Sprintf(listVmsNICsAndDisksQueryTemplate, benignArgs...))

	table := []struct {
		description   string
		resourceGroup string
		clusterKey    string
		roleKey       string
		expectedArgs  []any
	}{
		{
			// Without escaping, the quote closes the literal early, removing the
			// resource-group filter and widening the query to the entire subscription.
			description:   "single quote in resource group",
			resourceGroup: "rg' | project name //",
			clusterKey:    clusterKey,
			roleKey:       roleKey,
			expectedArgs:  []any{`rg\' | project name //`, clusterKey, roleKey},
		},
		{
			// Without escaping, the trailing backslash escapes the closing quote.
			description:   "trailing backslash in resource group",
			resourceGroup: `rg\`,
			clusterKey:    clusterKey,
			roleKey:       roleKey,
			expectedArgs:  []any{`rg\\`, clusterKey, roleKey},
		},
		{
			// Without escaping, the tag filter becomes always-true and matches
			// resources belonging to other clusters.
			description:   "single quote in cluster tag key",
			resourceGroup: benignRG,
			clusterKey:    clusterKey + "' or 1==1 //",
			roleKey:       roleKey,
			expectedArgs:  []any{benignRG, clusterKey + `\' or 1==1 //`, roleKey},
		},
		{
			description:   "backslash followed by single quote in cluster tag key",
			resourceGroup: benignRG,
			clusterKey:    clusterKey + `\' or 1==1 //`,
			roleKey:       roleKey,
			expectedArgs:  []any{benignRG, clusterKey + `\\\' or 1==1 //`, roleKey},
		},
		{
			description:   "single quote in role tag key",
			resourceGroup: benignRG,
			clusterKey:    clusterKey,
			roleKey:       roleKey + "' or 1==1 //",
			expectedArgs:  []any{benignRG, clusterKey, roleKey + `\' or 1==1 //`},
		},
		{
			description:   "trailing backslash in role tag key",
			resourceGroup: benignRG,
			clusterKey:    clusterKey,
			roleKey:       roleKey + `\`,
			expectedArgs:  []any{benignRG, clusterKey, roleKey + `\\`},
		},
		{
			description:   "all inputs malicious",
			resourceGroup: "rg' | project name //",
			clusterKey:    clusterKey + "' or 1==1 //",
			roleKey:       roleKey + `\`,
			expectedArgs:  []any{`rg\' | project name //`, clusterKey + `\' or 1==1 //`, roleKey + `\\`},
		},
	}

	for _, entry := range table {
		t.Run(entry.description, func(t *testing.T) {
			g := NewWithT(t)
			tags := map[string]string{entry.clusterKey: "1", entry.roleKey: "1"}
			args, err := prepareQueryTemplateArgs(entry.resourceGroup, tags)
			g.Expect(err).ToNot(HaveOccurred())

			// Every interpolated value must be escaped so it stays inside its KQL string literal.
			g.Expect(args).To(Equal(entry.expectedArgs))

			query := fmt.Sprintf(listVmsNICsAndDisksQueryTemplate, args...)
			for _, arg := range entry.expectedArgs {
				g.Expect(query).To(ContainSubstring(arg.(string)))
			}
			// The query structure must be identical to the benign one.
			g.Expect(countUnescapedSingleQuotes(query)).To(Equal(expectedQuoteCount))
		})
	}
}

// countUnescapedSingleQuotes counts single quotes that are not preceded by an escaping
// backslash, i.e. the quotes that actually open or close KQL string literals.
func countUnescapedSingleQuotes(s string) int {
	count := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++ // skip the escaped character
		case '\'':
			count++
		}
	}
	return count
}
