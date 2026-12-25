//go:build integration

package integration_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/trustattic/trustattic-cli/testing/integration"
)

func TestProjectFlow(t *testing.T) {
	suite.Run(t, new(ProjectFlowSuite))
}

type ProjectFlowSuite struct {
	integration.BaseTestSuite
}

func (s *ProjectFlowSuite) TestListGetWhoami() {
	out, errOut, err := s.RunCLI("project", "list", "--output", "json")
	s.Require().NoError(err, "stdout: %s\nstderr: %s", out, errOut)

	var list struct {
		Data []struct {
			Slug string `json:"slug"`
		} `json:"data"`
	}
	s.Require().NoError(json.Unmarshal([]byte(out), &list))
	var slugs []string
	for _, p := range list.Data {
		slugs = append(slugs, p.Slug)
	}
	s.Require().Contains(slugs, s.Project, "the bootstrapped project is not in 'project list': %s", out)

	out, errOut, err = s.RunCLI("project", "get", s.Project, "--output", "json")
	s.Require().NoError(err, "stdout: %s\nstderr: %s", out, errOut)
	s.Require().Contains(out, s.Project)

	out, errOut, err = s.RunCLI("whoami", "--output", "json")
	s.Require().NoError(err, "stdout: %s\nstderr: %s", out, errOut)
	s.Require().Contains(out, `"id"`)
}
