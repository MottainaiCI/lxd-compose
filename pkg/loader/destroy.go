/*
Copyright © 2020-2026 Daniele Rondina <geaaru@macaronios.org>
See AUTHORS and LICENSE for the license details and contributors.
*/
package loader

import (
	"errors"
	"fmt"

	"github.com/MottainaiCI/lxd-compose/pkg/executor"
	base "github.com/MottainaiCI/lxd-compose/pkg/executor/base"
	specs "github.com/MottainaiCI/lxd-compose/pkg/specs"
)

func (i *LxdCInstance) DestroyProject(projectName string) error {

	env := i.GetEnvByProjectName(projectName)
	if env == nil {
		return errors.New("No environment found for project " + projectName)
	}

	proj := env.GetProjectByName(projectName)
	if proj == nil {
		return errors.New("No project found with name " + projectName)
	}

	if i.NodesPrefix != "" {
		proj.SetNodesPrefix(i.NodesPrefix)
	}

	// Retrieve pre-project-shutdown/post-project-shutdown hooks
	preProjHooks := proj.GetHooks4Nodes("pre-project-shutdown", []string{"*"})
	postProjHooks := proj.GetHooks4Nodes("post-project-shutdown", []string{"*"})

	// Execute pre-project hooks
	i.Logger.Debug(fmt.Sprintf(
		"[%s] Running %d pre-project-shutdown hooks... ", projectName, len(preProjHooks)))
	err := i.ProcessHooks(&preProjHooks, proj, nil, nil)
	if err != nil {
		return err
	}

	for _, grp := range proj.Groups {

		if !grp.ToProcess(i.GroupsEnabled, i.GroupsDisabled) {
			i.Logger.Debug("Skipped group ", grp.Name)
			continue
		}

		err := i.DestroyGroup(&grp, proj, env)
		if err != nil {
			return err
		}

	}

	// Execute pre-project hooks
	i.Logger.Debug(fmt.Sprintf(
		"[%s] Running %d post-project-shutdown hooks... ", projectName, len(postProjHooks)))
	err = i.ProcessHooks(&postProjHooks, proj, nil, nil)

	return err
}

func (i *LxdCInstance) DestroyGroup(group *specs.LxdCGroup, proj *specs.LxdCProject, env *specs.LxdCEnvironment) error {

	// Initialize executor
	executor := executor.NewLxdCExecutor(group.ConnectionType,
		group.Connection,
		i.Config.GetGeneral().LxdConfDir, []string{}, group.Ephemeral,
		i.Config.GetLogging().CmdsOutput,
		i.Config.GetLogging().RuntimeCmdsOutput)
	err := executor.Setup()
	if err != nil {
		i.Logger.Error("Error on initialize executor for group " + group.Name + ": " + err.Error())
		return err
	}

	// Retrieve pre-group hooks from project
	preGroupHooks := proj.GetHooks4Nodes(specs.HookPreGroupShutdown, []string{"*"})
	// Retrieve pre-group hooks from group
	preGroupHooks = append(preGroupHooks,
		group.GetHooks4Nodes(specs.HookPreGroupShutdown, []string{"*"})...)

	// Run pre-group hooks
	i.Logger.Debug(fmt.Sprintf(
		"[%s - %s] Running %d %s hooks... ", proj.Name, group.Name,
		len(preGroupHooks), specs.HookPreGroupShutdown))
	err = i.ProcessHooks(&preGroupHooks, proj, group, nil)
	if err != nil {
		return err
	}

	for _, node := range group.Nodes {

		isPresent, err := executor.IsPresentContainer(node.GetName())
		if err != nil {
			i.Logger.Error("Error on check if " + base.InstanceLabel(group.InstanceType) + " " + node.GetName() +
				" is present: " + err.Error())
			return err
		}

		if isPresent {

			// Retrieve and run pre-node-shutdown hooks of the node from project
			preNodeShutdownHooks := i.GetNodeHooks4Event(specs.HookPreNodeShutdown, proj, group, &node)
			err = i.ProcessHooks(&preNodeShutdownHooks, proj, group, &node)
			if err != nil {
				return err
			}

			err = executor.DeleteContainer(node.GetName())
			if err != nil {
				i.Logger.Error("Error on destroy " + base.InstanceLabel(group.InstanceType) + " " + node.GetName() +
					": " + err.Error())
				return err
			}

			// Retrieve and run post-node-shutdown hooks of the node from project
			postNodeShutdownHooks := i.GetNodeHooks4Event(specs.HookPostNodeShutdown,
				proj, group, &node)
			err = i.ProcessHooks(&postNodeShutdownHooks, proj, group, &node)
			if err != nil {
				return err
			}

		}

	}

	// Retrieve post-group hooks from project
	postGroupHooks := proj.GetHooks4Nodes(specs.HookPostGroupShutdown, []string{"*"})
	postGroupHooks = append(postGroupHooks,
		group.GetHooks4Nodes(specs.HookPostGroupShutdown, []string{"*"})...)

	i.Logger.Debug(fmt.Sprintf(
		"[%s - %s] Running %d %s hooks... ", proj.Name, group.Name,
		len(postGroupHooks), specs.HookPostGroupShutdown))
	err = i.ProcessHooks(&postGroupHooks, proj, group, nil)

	return err
}
