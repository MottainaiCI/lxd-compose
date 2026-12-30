/*
Copyright © 2020-2026 Daniele Rondina <geaaru@macaronios.org>
See AUTHORS and LICENSE for the license details and contributors.
*/
package lxd

import (
	"fmt"
	"time"

	base "github.com/MottainaiCI/lxd-compose/pkg/executor/base"

	lxd "github.com/canonical/lxd/client"
	lxd_api "github.com/canonical/lxd/shared/api"
	lxd_cli "github.com/canonical/lxd/shared/cmd"
)

func (e *LxdExecutor) LaunchContainer(name, fingerprint string, profiles []string) error {
	return e.LaunchContainerType(name, fingerprint, profiles, map[string]string{}, e.Ephemeral)
}

func (e *LxdExecutor) LaunchContainerWithConfig(name, fingerprint string, profiles []string, configMap map[string]string) error {
	return e.LaunchContainerType(name, fingerprint, profiles, configMap, e.Ephemeral)
}

func (e *LxdExecutor) LaunchContainerType(name, fingerprint string, profiles []string, configMap map[string]string, ephemeral bool) error {

	var err error
	var image *lxd_api.Image
	var remoteOperation lxd.RemoteOperation
	var opInfo *lxd_api.Operation

	if len(profiles) == 0 {
		profiles = []string{"default"}
	}

	// Note: Avoid to create devece map for root /. We consider to handle this
	//       as profile. Same for different storage.
	devicesMap := map[string]map[string]string{}

	// Retrieve image info
	image, _, err = e.LxdClient.GetImage(fingerprint)
	if err != nil {
		return err
	}

	if e.IsVM() && !e.LxdClient.HasExtension("virtual-machines") {
		return fmt.Errorf("the server doesn't support the virtual machines")
	}
	if t := image.Type; t != "" && t != e.GetInstanceType() {
		return fmt.Errorf("the image %s is for the type %s and not for %s", fingerprint, t, e.GetInstanceType())
	}

	// Setup container creation request
	req := lxd_api.InstancesPost{
		Name: name,
		Type: lxd_api.InstanceType(e.GetInstanceType()),
	}
	req.Config = configMap
	req.Devices = devicesMap
	req.Profiles = profiles
	req.Ephemeral = ephemeral

	// Create the container
	remoteOperation, err = e.LxdClient.CreateInstanceFromImage(e.LxdClient, *image, req)
	if err != nil {
		return fmt.Errorf("error on create instance from image: %s", err)
	}

	// Watch the background operation
	progress := lxd_cli.ProgressRenderer{
		Format: "Retrieving image: %s",
		Quiet:  false,
	}

	_, err = remoteOperation.AddHandler(progress.UpdateOp)
	if err != nil {
		progress.Done("")
		return err
	}

	err = e.WaitOperation(remoteOperation, &progress)
	if err != nil {
		progress.Done("")
		return err
	}
	progress.Done("")

	// Extract the container name
	opInfo, err = remoteOperation.GetTarget()
	if err != nil {
		return fmt.Errorf("error on retrieve opInfo for %s: %s", e.GetInstanceLabel(), err)
	}

	// LXD instance with operation_metadata_entity_url doesn't supply attributes
	// Resources["instances"]. We can check metadata[entity_url]
	if e.LxdClient.HasExtension("operation_metadata_entity_url") {
		_, ok := opInfo.Metadata["entity_url"]
		if !ok {
			return fmt.Errorf("didn't get any affected image, instance or snapshot from server")
		}
	} else {
		instances, ok := opInfo.Resources["instances"]
		if !ok || len(instances) == 0 {
			// Try using the older "containers" field
			instances, ok = opInfo.Resources["containers"]
			if !ok || len(instances) == 0 {
				return fmt.Errorf("didn't get any affected image, instance or snapshot from server")
			}
		}
	}

	e.Emitter.Emits(base.LxdContainerCreated, map[string]interface{}{
		"name":      name,
		"profiles":  profiles,
		"ephemeral": e.Ephemeral,
	})

	// Start container
	return e.StartContainer(name)
}

func (e *LxdExecutor) WaitOperation(rawOp interface{}, p *lxd_cli.ProgressRenderer) error {
	var err error = nil

	// NOTE: currently on ARM we have a weird behavior where the process that waits
	//       for LXD operation often remain blocked. It seems related to a concurrency
	//       problem on initializing Golang channel.
	//       As a workaround, I sleep some seconds before waiting for a response.

	duration, err := time.ParseDuration(fmt.Sprintf("%ds", e.WaitSleep))
	if err == nil {
		time.Sleep(duration)
	}

	// TODO: Verify if could be a valid idea permit to use wait not cancelable.
	// err = op.Wait()

	if p != nil {
		err = lxd_cli.CancelableWait(rawOp, p)
	} else {
		err = lxd_cli.CancelableWait(rawOp, nil)
	}

	return err
}

func (e *LxdExecutor) DoAction2Container(name, action string) error {
	var err error
	var ephemeral bool
	var containerStatus string
	var operation lxd.Operation

	instance, _, err := e.LxdClient.GetInstance(name)
	if err != nil {
		if action == "stop" {
			e.Emitter.WarnLog(false,
				fmt.Sprintf("Instance %s not found. Already stopped nothing to do.", name))
			return nil
		}
		return err
	}
	ephemeral = instance.Ephemeral
	label := base.InstanceLabel(instance.Type)
	containerStatus = instance.Status

	if action == "start" && containerStatus == "Started" {
		e.Emitter.WarnLog(false,
			fmt.Sprintf("The %s %s is already started!", label, name))
		return nil
	} else if action == "stop" && containerStatus == "Stopped" {

		if ephemeral {
			// POST: the container is stopped and/or in a weird status. I delete it.
			e.Emitter.WarnLog(false,
				fmt.Sprintf("The %s %s is already stopped but ephemeral. Forcing delete.", label, name))

			var currOper lxd.Operation

			// Delete container
			currOper, err = e.LxdClient.DeleteInstance(name, true)

			if err != nil {
				e.Emitter.ErrorLog(false, "Error on delete "+label+": "+err.Error())
				return err
			}
			_ = e.WaitOperation(currOper, nil)

		} else {
			e.Emitter.WarnLog(false,
				fmt.Sprintf("The %s %s is already stopped!", label, name))
		}
		return nil
	}

	req := lxd_api.InstanceStatePut{
		Action:   action,
		Timeout:  120,
		Force:    action == "stop" && e.ForceStop,
		Stateful: false,
	}

	operation, err = e.LxdClient.UpdateInstanceState(name, req, "")

	if err != nil {
		e.Emitter.ErrorLog(false, "Error on update "+label+" state: "+err.Error())
		return err
	}

	progress := lxd_cli.ProgressRenderer{
		Quiet: false,
	}

	_, err = operation.AddHandler(progress.UpdateOp)
	if err != nil {
		e.Emitter.ErrorLog(false, "Error on add handler to progress bar: "+err.Error())
		progress.Done("")
		return err
	}

	err = e.WaitOperation(operation, &progress)
	progress.Done("")
	if err != nil {
		e.Emitter.ErrorLog(false,
			fmt.Sprintf("Error on %s %s %s: %s", action, label, name, err))
		return err
	}

	if action == "start" {
		e.Emitter.Emits(base.LxdContainerStarted, map[string]interface{}{
			"name": name,
		})

	} else {
		e.Emitter.Emits(base.LxdContainerStopped, map[string]interface{}{
			"name": name,
		})
	}

	return nil
}

// Retrieve Image from alias or fingerprint to a specific remote.
func (e *LxdExecutor) GetImage(image string, remote lxd.ImageServer) (*lxd_api.Image, error) {
	var err error
	var img *lxd_api.Image
	var aliasEntry *lxd_api.ImageAliasesEntry

	img, _, err = remote.GetImage(image)
	if err != nil {
		// POST: no image found with input fingerprint
		//       Try to search an image as alias.

		connInfo, _ := remote.GetConnectionInfo()
		remoteURL := ""
		if connInfo != nil {
			remoteURL = connInfo.URL
		}

		// Check if exists an image with input alias
		// The same alias could have an image for every type.
		aliasEntry, _, err = remote.GetImageAliasType(e.GetInstanceType(), image)
		if err != nil {
			e.Emitter.DebugLog(false,
				fmt.Sprintf("On search image with alias %s receive from remote '%s': %s",
					image, remoteURL, err.Error()))
			img = nil
		} else {
			// POST: Find image with alias and so I try to retrieve api.Image
			//       object with all information.
			img, _, err = remote.GetImage(aliasEntry.Target)
		}
	}

	return img, err
}

// Delete alias from image of a specific ContainerServer if available
func (e *LxdExecutor) DeleteImageAliases4Alias(imageAlias string, server lxd.InstanceServer) error {
	var err error
	var img *lxd_api.Image

	img, _ = e.GetImage(imageAlias, server)
	if img != nil {
		err = e.DeleteImageAliases(img, server)
	}

	return err
}

// Delete all local alias defined on input Image to avoid conflict on pull.
func (e *LxdExecutor) DeleteImageAliases(image *lxd_api.Image, server lxd.InstanceServer) error {
	for _, alias := range image.Aliases {
		// Retrieve image with alias
		aliasEntry, _, _ := server.GetImageAlias(alias.Name)
		if aliasEntry != nil {
			// TODO: See how handle correctly this use case
			e.Emitter.DebugLog(false,
				fmt.Sprintf("Found old image %s with alias %s. I drop alias from it.",
					aliasEntry.Target, alias.Name))

			err := server.DeleteImageAlias(alias.Name)
			if err != nil {
				return err
			}
		}
	}

	return nil
}

func (e *LxdExecutor) CopyImage(imageFingerprint string, remote lxd.ImageServer, to lxd.InstanceServer) error {
	var err error

	// Get the image information
	i, _, err := remote.GetImage(imageFingerprint)
	if err != nil {
		return err
	}

	// NOTE: we can't use copy aliases here because
	//       LXD doesn't handle correctly concurrency copy
	//       of the same image.
	//       I use i.Aliases after that image is been copied.
	copyArgs := &lxd.ImageCopyArgs{
		Public:     true,
		AutoUpdate: false,
	}

	// Ask LXD to copy the image from the remote server
	// CopyImage return an lxd.RemoteOperation does not implement lxd.Operation
	// (missing Cancel method) so DownloadImage is not s
	remoteOperation, err := to.CopyImage(remote, *i, copyArgs)
	if err != nil {
		e.Emitter.ErrorLog(false,
			"Error on create copy image task "+err.Error())
		return err
	}

	// Watch the background operation
	progress := lxd_cli.ProgressRenderer{
		Format: "Retrieving image: %s",
		Quiet:  false,
	}

	_, err = remoteOperation.AddHandler(progress.UpdateOp)
	if err != nil {
		progress.Done("")
		return err
	}

	err = e.WaitOperation(remoteOperation, &progress)
	progress.Done("")
	if err != nil {
		e.Emitter.ErrorLog(false, "Error on copy image "+err.Error())
		return err
	}

	// Add aliases to images
	for _, alias := range i.Aliases {
		// Ignore error for handle parallel fetching.
		e.AddAlias2Image(i.Fingerprint, alias, e.LxdClient)
	}

	e.Emitter.DebugLog(false, fmt.Sprintf("Image %s copy locally.", imageFingerprint))

	return nil
}

func (e *LxdExecutor) DownloadImage(imageFingerprint string, remote lxd.ImageServer) error {
	return e.CopyImage(imageFingerprint, remote, e.LxdClient)
}

func (e *LxdExecutor) AddAlias2Image(fingerprint string, alias lxd_api.ImageAlias,
	server lxd.InstanceServer) error {
	aliasPost := lxd_api.ImageAliasesPost{}
	aliasPost.Name = alias.Name
	aliasPost.Description = alias.Description
	aliasPost.Target = fingerprint
	return server.CreateImageAlias(aliasPost)
}

func (e *LxdExecutor) FindImage(image, imageRemoteServer string) (string, lxd.ImageServer, string, error) {
	var err error
	var tmp_srv, srv lxd.ImageServer
	var img, tmp_img *lxd_api.Image
	var fingerprint string = ""
	var srv_name string = ""

	if imageRemoteServer == "" && !e.P2PMode {
		// Force images if p2m mode is disabled.
		imageRemoteServer = "images"
	}

	for remote, server := range e.LxdConfig.Remotes {

		if remote == "local" && e.LocalDisable {
			continue
		}

		if imageRemoteServer != "" && remote != imageRemoteServer && !e.P2PMode {

			e.Emitter.DebugLog(false, fmt.Sprintf(
				"Skipping remote %s. I will use %s.", remote, imageRemoteServer))
			continue
		}

		if e.IsRemoteExcluded(remote) {
			e.Emitter.DebugLog(false, fmt.Sprintf(
				"Skipping remote %s. Remote excluded.", remote))
			continue
		}

		e.Emitter.DebugLog(false, fmt.Sprintf(
			"Found remote %s. I will search the image %s",
			remote, image))
		tmp_srv, err = e.LxdConfig.GetImageServer(remote)
		if err != nil {
			err = nil

			e.Emitter.ErrorLog(false, fmt.Sprintf(
				"Error on retrieve ImageServer for remote %s at addr %s",
				remote, server.Addr,
			))
			continue
		}
		tmp_img, err = e.GetImage(image, tmp_srv)
		if err != nil {
			// POST: No image found with input alias/fingerprint.
			//       I go ahead to next remote
			err = nil
			continue
		}

		if img != nil {
			// POST: A previous image is already found
			if tmp_img.CreatedAt.After(img.CreatedAt) {
				img = tmp_img
				srv = tmp_srv
				srv_name = remote
				fingerprint = img.Fingerprint
			}
		} else {
			// POST: first image matched
			img = tmp_img
			fingerprint = img.Fingerprint
			srv = tmp_srv
			srv_name = remote
		}
	}

	if fingerprint == "" {
		err = fmt.Errorf("No image found with alias or fingerprint %s", image)
	}

	return fingerprint, srv, srv_name, err
}

func (l *LxdExecutor) CreateImageFromContainer(containerName string, aliases []string,
	properties map[string]string, compressionAlgorithm string, public bool) (string, error) {

	var err error
	imageAliases := []lxd_api.ImageAlias{}
	compression := "none"

	// TODO: Check how enable Expires on image created.

	// Check if there is already a local image with same alias. If yes I drop alias.
	for _, aliasName := range aliases {
		aliasEntry, _, _ := l.LxdClient.GetImageAlias(aliasName)
		if aliasEntry != nil {
			l.Emitter.DebugLog(false, fmt.Sprintf(
				"Found old image %s with alias %s. I drop alias from it.",
				aliasEntry.Target, aliasName))

			err = l.LxdClient.DeleteImageAlias(aliasName)
			if err != nil {
				return "", err
			}
		}

		// Reformat aliases
		alias := lxd_api.ImageAlias{}
		alias.Name = aliasName
		imageAliases = append(imageAliases, alias)
	}

	if compressionAlgorithm != "" {
		compression = compressionAlgorithm
	}

	// Create the image
	req := lxd_api.ImagesPost{
		Source: &lxd_api.ImagesPostSource{
			Type: lxd_api.SourceType(l.GetInstanceType()),
			Name: containerName,
		},
		// CompressionAlgorithm contains name of the binary called by LXD for compression.
		// For any customization create custom script that wrap compression tools.
		CompressionAlgorithm: compression,
	}
	req.Properties = properties
	req.Public = public

	// TODO: Take time and calculate how much time is required for create image
	l.Emitter.InfoLog(false,
		fmt.Sprintf("Starting creation of Image with aliases %s...", aliases))

	op, err := l.LxdClient.CreateImage(req, nil)
	if err != nil {
		return "", err
	}

	err = l.WaitOperation(nil, nil)
	if err != nil {
		return "", err
	}

	opAPI := op.Get()

	// Grab the fingerprint
	fingerprint := opAPI.Metadata["fingerprint"].(string)

	// Get the source image
	_, _, err = l.LxdClient.GetImage(fingerprint)
	if err != nil {
		return "", err
	}

	l.Emitter.InfoLog(false, fmt.Sprintf(
		"For instance %s created image %s. Adding aliases %s to image.",
		containerName, fingerprint, aliases))

	for _, alias := range imageAliases {
		aliasPost := lxd_api.ImageAliasesPost{}
		aliasPost.Name = alias.Name
		aliasPost.Target = fingerprint
		err := l.LxdClient.CreateImageAlias(aliasPost)
		if err != nil {
			return "", fmt.Errorf("Failed to create alias %s", alias.Name)
		}
	}

	return fingerprint, nil
}
