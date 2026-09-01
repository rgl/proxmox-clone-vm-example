package main

import (
	"context"
	"crypto/tls"
	_ "embed"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/luthermonson/go-proxmox"
)

//go:embed provision/provision.ps1
var provisionWindowsScript string

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}))

	isLinuxVM := !strings.Contains(os.Getenv("PROXMOX_VM_TAGS"), "windows")

	ctx := context.Background()

	logger.Debug("starting proxmox template search",
		"proxmox_url", os.Getenv("PROXMOX_URL"),
		"proxmox_node", os.Getenv("PROXMOX_NODE"),
		"proxmox_username", os.Getenv("PROXMOX_USERNAME"),
	)

	client := proxmox.NewClient(os.Getenv("PROXMOX_URL"),
		proxmox.WithProxyFromEnvironment(),
		proxmox.WithHTTPClient(&http.Client{
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{
					InsecureSkipVerify: true,
				},
			},
		}),
		proxmox.WithCredentials(&proxmox.Credentials{
			Username: os.Getenv("PROXMOX_USERNAME"),
			Password: os.Getenv("PROXMOX_PASSWORD"),
		}),
	)

	logger.Debug("fetching node", "node_name", os.Getenv("PROXMOX_NODE"))
	node, err := client.Node(ctx, os.Getenv("PROXMOX_NODE"))
	if err != nil {
		logger.Error("failed to get node",
			"node_name", os.Getenv("PROXMOX_NODE"),
			"error", err,
		)
		os.Exit(1)
	}
	version, err := node.Version(ctx)
	if err != nil {
		logger.Error("failed to get node version",
			"node_name", os.Getenv("PROXMOX_NODE"),
			"error", err,
		)
		os.Exit(1)
	}
	logger.Debug("node retrieved successfully",
		"node_name", node.Name,
		"node_version", version.Version,
	)

	vm, err := createVM(ctx, logger, node, isLinuxVM)
	if err != nil {
		logger.Error("failed to create vm",
			"node_name", os.Getenv("PROXMOX_NODE"),
			"error", err,
		)
		os.Exit(1)
	}

	fmt.Println("press ENTER to destroy the vm")
	fmt.Scanln()

	err = destroyVM(ctx, logger, vm)
	if err != nil {
		logger.Error("failed to destroy vm",
			"node_name", os.Getenv("PROXMOX_NODE"),
			"error", err,
		)
		os.Exit(1)
	}
}

func hasTags(tags string, requiredTags string) bool {
	if tags == "" {
		return false
	}

	tagMap := make(map[string]bool)
	for tag := range strings.SplitSeq(tags, ";") {
		tagMap[tag] = true
	}

	for tag := range strings.SplitSeq(requiredTags, ";") {
		if !tagMap[tag] {
			return false
		}
	}

	return true
}

func createVM(ctx context.Context, logger *slog.Logger, node *proxmox.Node, isLinuxVM bool) (*proxmox.VirtualMachine, error) {
	logger.Debug("fetching virtual machines from node", "node_name", node.Name)
	vms, err := node.VirtualMachines(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get virtual machines. node_name=%s: %w", node.Name, err)
	}
	logger.Debug("searching for template with tags",
		"required_tags", os.Getenv("PROXMOX_VM_TEMPLATE_TAGS"),
	)
	var template *proxmox.VirtualMachine
	for _, vm := range vms {
		if !vm.Template {
			continue
		}

		logger.Debug("checking template",
			"template_name", vm.Name,
			"template_vmid", vm.VMID,
			"template_tags", vm.Tags,
		)

		if hasTags(vm.Tags, os.Getenv("PROXMOX_VM_TEMPLATE_TAGS")) {
			template = vm
			logger.Info("found matching template",
				"template_name", vm.Name,
				"template_vmid", vm.VMID,
				"template_tags", vm.Tags,
			)
			break
		}
	}

	if template == nil {
		return nil, fmt.Errorf("could not find vm template with required tags. required_tags=%s", os.Getenv("PROXMOX_VM_TEMPLATE_TAGS"))
	}

	logger.Debug("template search completed successfully",
		"template_name", template.Name,
		"template_vmid", template.VMID,
		"template_tags", template.Tags,
	)

	vmid, cloneTask, err := template.Clone(ctx, &proxmox.VirtualMachineCloneOptions{
		Name:        "proxmox-clone-vm-example",
		Description: "TODO description",
	})
	if err != nil {
		return nil, fmt.Errorf("failed to initiate template clone. template_id=%v. vm_id=%d: %w", template.VMID, vmid, err)
	}
	logger.Info("waiting for clone task to complete")
	err = cloneTask.WaitFor(ctx, 300)
	if err != nil {
		logger.Error("error waiting for clone task",
			"task_upid", cloneTask.UPID,
			"error", err,
		)
		return nil, err
	}
	if cloneTask.Status != "stopped" {
		logger.Error("clone task did not complete successfully",
			"task_upid", cloneTask.UPID,
			"status", cloneTask.Status,
		)
		return nil, fmt.Errorf("clone task did not complete successfully. task_upid=%v. status=%s.", cloneTask.UPID, cloneTask.Status)
	}

	logger.Info("clone task completed successfully",
		"vm_id", vmid,
	)

	logger.Info("retrieving VM")
	vm, err := node.VirtualMachine(ctx, vmid)
	if err != nil {
		return nil, fmt.Errorf("failed to get VM. vm_id=%d: %w", vmid, err)
	}

	logger.Info("configuring VM tags",
		"vm_id", vm.VMID,
		"vm_name", vm.Name,
	)
	vm.VirtualMachineConfig.Tags = os.Getenv("PROXMOX_VM_TAGS")
	vm.SplitTags()
	// see https://pve.proxmox.com/pve-docs/api-viewer/#/nodes/{node}/qemu/{vmid}/config
	configTask, err := vm.Config(ctx, proxmox.VirtualMachineOption{
		Name:  "tags",
		Value: vm.VirtualMachineConfig.Tags,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to configure VM tags. vm_id=%d: %w", vmid, err)
	}
	logger.Info("waiting for VM to configure tags",
		"task_upid", configTask.UPID,
	)
	err = configTask.WaitFor(ctx, 300)
	if err != nil {
		return nil, fmt.Errorf("error waiting for VM to configure tags. task_upid=%s: %w", configTask.UPID, err)
	}

	// windows: patch the vm config to nudge windows into doing ssd trim.
	// NB when using a qemu/kvm based hypervisor, ssd trim is only available when
	//    discard_granularity is set to 8K (or higher), otherwise,
	//    defrag.exe C: /H /L fails as: Incorrect function. (0x80070001) error.
	//    NB when using proxmox, there is no explicit way to set discard_granularity.
	//       it could be set using qemu_additional_args argument, but when using
	//       non-root user token, that fails as: only root can set 'args' config, so
	//       we do not do it.
	//    see lsblk -o NAME,PHY-SEC,LOG-SEC,DISC-GRAN,DISC-ALN
	//    see fsutil.exe behavior query DisableDeleteNotify
	//    see /etc/libvirt/qemu/{vm_name}.xml (when using libvirt).
	//    see /etc/pve/qemu-server/{vm_id}.conf (when using proxmox).
	//    see https://github.com/virtio-win/kvm-guest-drivers-windows/issues/1574
	//    see https://github.com/rgl/windows-vagrant/commit/d59a88cef42125b46392133e9559d23a6169c278
	if !isLinuxVM {
		logger.Info("configuring VM ssd trim",
			"vm_id", vm.VMID,
			"vm_name", vm.Name,
		)
		// NB this could also be done in each disk config. but since the
		//    proxmox ui does not have a way for that, it seemed safer to set
		//    it as a arg.
		// TODO get the disk devices from the actual VM config instead of blindly setting scsi0.
		// see https://pve.proxmox.com/pve-docs/api-viewer/#/nodes/{node}/qemu/{vmid}/config
		configTask, err := vm.Config(ctx, proxmox.VirtualMachineOption{
			Name: "args",
			Value: fmt.Sprintf("%s %s",
				vm.VirtualMachineConfig.Args,
				"-set device.scsi0.discard_granularity=8K"),
		})
		if err != nil {
			return nil, fmt.Errorf("failed to configure VM ssd trim. vm_id=%d: %w", vmid, err)
		}
		logger.Info("waiting for VM to configure ssd trim",
			"task_upid", configTask.UPID,
		)
		err = configTask.WaitFor(ctx, 300)
		if err != nil {
			return nil, fmt.Errorf("error waiting for VM to configure ssd trim. task_upid=%s: %w", configTask.UPID, err)
		}
	}

	var cloudInitUserData string
	if isLinuxVM {
		logger.Info("configuring cloud-init",
			"vm_id", vm.VMID,
			"vm_name", vm.Name,
		)
		// create the cloud-init cloud-config.
		// NB cloud-init executes **all** these parts regardless of their result. they
		//    should be idempotent.
		// NB the output is saved at /var/log/cloud-init-output.log
		// see cloud-init schema --system --annotate
		// see cloud-init status --long --wait
		// see journalctl -u cloud-init
		// see /run/cloud-init/*.log
		// see https://cloudinit.readthedocs.io/en/latest/topics/examples.html#disk-setup
		// see https://cloudinit.readthedocs.io/en/latest/topics/datasources/nocloud.html#datasource-nocloud
		// see https://pve.proxmox.com/wiki/Cloud-Init_Support
		cloudConfig := CloudConfig{
			RunCmd: []string{
				"echo 'Hello from cloud-config runcmd!'",
			},
		}
		cloudInitUserData, err = NewCloudConfig(cloudConfig)
		if err != nil {
			return nil, fmt.Errorf("failed to create cloud-init cloud-config document. vm_id=%d: %w", vmid, err)
		}
	} else {
		logger.Info("configuring cloudbase-init",
			"vm_id", vm.VMID,
			"vm_name", vm.Name,
		)
		// create the cloudbase-init cloud-config.
		// see https://github.com/cloudbase/cloudbase-init
		// see https://cloudbase-init.readthedocs.io/en/1.1.8/userdata.html#cloud-config
		// see https://cloudbase-init.readthedocs.io/en/1.1.8/userdata.html#userdata
		// see https://pve.proxmox.com/wiki/Cloud-Init_Support
		cloudConfig := CloudConfig{
			// these runcmd commands are concatenated together in a single batch script and then executed by cmd.exe.
			// NB this script will be executed as the cloudbase-init user (which is in the Administrators group).
			// NB this script will be executed by the cloudbase-init service once, but to be safe, make sure its idempotent.
			// NB the output of this script appears on the cloudbase-init.log file when the
			//    debug mode is enabled, otherwise, you will only have the exit code.
			RunCmd: []string{
				"echo 'Hello from cloud-config runcmd!'",
			},
		}
		cloudInitUserData, err = NewCloudConfig(cloudConfig)
		if err != nil {
			return nil, fmt.Errorf("failed to create cloud-init cloud-config document. vm_id=%d: %w", vmid, err)
		}
		cloudInitUserData, err = NewCloudInit(
			NewCloudConfigPart(cloudInitUserData),
			NewShellScriptPart("provision.ps1", provisionWindowsScript),
		)
		if err != nil {
			return nil, fmt.Errorf("failed to create cloud-init. vm_id=%d: %w", vmid, err)
		}
	}
	err = vm.CloudInit(ctx, "ide0", cloudInitUserData, "{}", "", "")
	if err != nil {
		return nil, fmt.Errorf("failed to create cloud-init cd-rom. vm_id=%d: %w", vmid, err)
	}

	logger.Info("starting the VM")
	startTask, err := vm.Start(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to start VM. vm_id=%d: %w", vmid, err)
	}
	logger.Info("waiting for VM to start",
		"task_upid", startTask.UPID,
	)
	err = startTask.WaitFor(ctx, 300)
	if err != nil {
		return nil, fmt.Errorf("error waiting for VM to start. task_upid=%s: %w", startTask.UPID, err)
	}

	logger.Info("waiting for VM agent",
		"task_upid", startTask.UPID,
	)
	err = vm.WaitForAgent(ctx, 500)
	if err != nil {
		return nil, fmt.Errorf("failed to wait for VM agent. vm_id=%d: %w", vmid, err)
	}

	if isLinuxVM {
		logger.Info("waiting for cloud-init to finish",
			"vm_id", vm.VMID,
			"task_upid", startTask.UPID,
		)
		pid, err := vm.AgentExec(ctx, []string{"cloud-init", "status", "--long", "--wait"}, "")
		if err != nil {
			return nil, fmt.Errorf("failed to exec cloud-init wait. vm_id=%d: %w", vmid, err)
		}
		status, err := vm.WaitForAgentExecExit(ctx, pid, 600) // 600s (10m).
		if err != nil {
			return nil, fmt.Errorf("failed to wait for cloud-init wait to finish. vm_id=%d: %w", vmid, err)
		}
		logger.Info("cloud-init finished",
			"vm_id", vm.VMID,
			"exit_code", status.ExitCode,
			"stderr", status.ErrData,
			"stdout", status.OutData,
		)
		if status.ExitCode != 0 {
			return nil, fmt.Errorf("cloud-init failed. vm_id=%d. exit_code=%d. err=%s. out=%s.", vmid, status.ExitCode, status.ErrData, status.OutData)
		}
		logger.Info("sending the ctrl+alt+f2 key combination", "vm_id", vm.VMID)
		err = vm.SendKey(ctx, "ctrl-alt-f2")
		if err != nil {
			return nil, fmt.Errorf("failed to send the ctrl+alt+f2 key combination. vm_id=%d: %w", vmid, err)
		}
	} else {
		logger.Info("waiting for cloudbase-init to finish",
			"vm_id", vm.VMID,
			"task_upid", startTask.UPID,
		)
		pid, err := vm.AgentExec(ctx, []string{"pwsh.exe", "-Command", "while ((Get-Service 'cloudbase-init').Status -ne 'Stopped') { Start-Sleep 5 }\n'DONE!'"}, "")
		if err != nil {
			return nil, fmt.Errorf("failed to exec cloudbase-init wait. vm_id=%d: %w", vmid, err)
		}
		status, err := vm.WaitForAgentExecExit(ctx, pid, 600) // 600s (10m).
		if err != nil {
			return nil, fmt.Errorf("failed to wait for cloudbase-init wait to finish. vm_id=%d: %w", vmid, err)
		}
		logger.Info("cloudbase-init finished",
			"vm_id", vm.VMID,
			"exit_code", status.ExitCode,
			"stderr", status.ErrData,
			"stdout", status.OutData,
		)
		output := strings.Split(strings.TrimSpace(status.OutData), "\n")
		if len(output) == 0 || output[len(output)-1] != "DONE!" {
			return nil, fmt.Errorf("cloudbase-init failed. vm_id=%d. exit_code=%d. err=%s. out=%s.", vmid, status.ExitCode, status.ErrData, status.OutData)
		}
		logger.Info("sending the ctrl+alt+delete key combination", "vm_id", vm.VMID)
		err = vm.SendKey(ctx, "ctrl-alt-delete")
		if err != nil {
			return nil, fmt.Errorf("failed to send the ctrl+alt+delete key combination. vm_id=%d: %w", vmid, err)
		}
	}

	networkInterfaces, err := vm.AgentGetNetworkIFaces(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get network addresses from agent. vm_id=%d. err=%s.", vmid, err)
	}
	for _, networkInterface := range networkInterfaces {
		logger.Info("network interface",
			"vm_id", vm.VMID,
			"name", networkInterface.Name,
			"hardware_address", networkInterface.HardwareAddress,
		)
		for _, ip_address := range networkInterface.IPAddresses {
			logger.Info("network interface ip address",
				"vm_id", vm.VMID,
				"name", networkInterface.Name,
				"mac_address", networkInterface.HardwareAddress,
				"ip_address_type", ip_address.IPAddressType,
				"ip_address", ip_address.IPAddress,
				"prefix", ip_address.Prefix,
			)
		}
	}

	return vm, nil
}

func destroyVM(ctx context.Context, logger *slog.Logger, vm *proxmox.VirtualMachine) error {
	logger.Info("stopping the VM")
	stopTask, err := vm.Stop(ctx)
	if err != nil {
		logger.Error("failed to stop VM",
			"vm_id", vm.VMID,
			"error", err,
		)
		return err
	}
	logger.Info("waiting for VM to stop",
		"task_upid", stopTask.UPID,
	)
	err = stopTask.WaitFor(ctx, 300)
	if err != nil {
		logger.Error("error waiting for VM to stop",
			"task_upid", stopTask.UPID,
			"error", err,
		)
		return err
	}

	logger.Info("deleting the VM cloud-init disk")
	err = vm.UnmountCloudInitISO(ctx, "ide0")
	if err != nil {
		logger.Error("failed to delete VM cloud-init disk",
			"vm_id", vm.VMID,
			"error", err,
		)
		return err
	}

	logger.Info("deleting the VM")
	deleteTask, err := vm.Delete(ctx, nil)
	if err != nil {
		logger.Error("failed to delete VM",
			"vm_id", vm.VMID,
			"error", err,
		)
		return err
	}
	logger.Info("waiting for VM to delete",
		"task_upid", deleteTask.UPID,
	)
	err = deleteTask.WaitFor(ctx, 300)
	if err != nil {
		logger.Error("error waiting for VM to delete",
			"task_upid", deleteTask.UPID,
			"error", err,
		)
		return err
	}

	return nil
}
