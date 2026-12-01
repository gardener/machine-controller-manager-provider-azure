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
	g := NewWithT(t)
	clusterKey := fmt.Sprintf("%s-shoot", utils.ClusterTagPrefix)
	roleKey := fmt.Sprintf("%s-node", utils.RoleTagPrefix)

	// A single quote in the resource group name would, without escaping, close the KQL
	// string literal early — removing the resource-group filter and widening the query
	// to the entire subscription.
	maliciousRG := "rg' | project name //"
	tags := map[string]string{clusterKey: "1", roleKey: "1"}
	args, err := prepareQueryTemplateArgs(maliciousRG, tags)
	g.Expect(err).ToNot(HaveOccurred())

	// The quote must be escaped so it stays inside the KQL string literal.
	g.Expect(args[0]).To(Equal(`rg\' | project name //`))

	// The escaped form must appear verbatim in the final query.
	query := fmt.Sprintf(listVmsNICsAndDisksQueryTemplate, args...)
	g.Expect(query).To(ContainSubstring(`rg\' | project name //`))
}
