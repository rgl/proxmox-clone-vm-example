# About

This creates and destroys a virtual machine using the [github.com/luthermonson/go-proxmox library](https://github.com/luthermonson/go-proxmox).

## Usage

Set your Proxmox host details:

```bash
cat >secrets.sh <<EOF
export PROXMOX_URL='https://192.168.8.21:8006/api2/json'
export PROXMOX_NODE='pve'
export PROXMOX_USERNAME='root@pam'
export PROXMOX_PASSWORD='vagrant'
# NB to capture the traffic using mitmproxy, start mitmweb in a different
#    shell, then enable the following if (i.e. change to if true).
if false; then
export http_proxy=http://127.0.0.1:8080
export https_proxy=http://127.0.0.1:8080
export no_proxy=
export SSL_CERT_FILE=/usr/local/shared/ca-certificates/mitmproxy-ca.crt
else
unset http_proxy
unset https_proxy
unset no_proxy
unset SSL_CERT_FILE
fi
EOF
source secrets.sh
```

Build:

```bash
go build
```

Create a Debian based VM:

```bash
# see https://github.com/rgl/debian-vagrant
PROXMOX_VM_TEMPLATE_TAGS='debian-13;template' \
PROXMOX_VM_TAGS='debian-13;proxmox-clone-vm-example' \
    ./proxmox-clone-vm-example
```

Create a Ubuntu based VM:

```bash
# see https://github.com/rgl/ubuntu-vagrant
PROXMOX_VM_TEMPLATE_TAGS='ubuntu-26.04;template' \
PROXMOX_VM_TAGS='ubuntu-26.04;proxmox-clone-vm-example' \
    ./proxmox-clone-vm-example
```

Create a Windows Server based VM:

```bash
# see https://github.com/rgl/windows-vagrant
PROXMOX_VM_TEMPLATE_TAGS='windows-2025-uefi;template' \
PROXMOX_VM_TAGS='windows-2025-uefi;proxmox-clone-vm-example' \
    ./proxmox-clone-vm-example
```

Create a Windows Client based VM:

```bash
# see https://github.com/rgl/windows-vagrant
PROXMOX_VM_TEMPLATE_TAGS='windows-11-24h2-uefi;template' \
PROXMOX_VM_TAGS='windows-11-24h2-uefi;proxmox-clone-vm-example' \
    ./proxmox-clone-vm-example
```

Access the Proxmox Host, and execute commands inside the windows VM (tru the
qemu agent that is running inside the VM):

```bash
ssh root@192.168.8.21
vm_id="$(qm list | perl -ane 'print $F[0] if $F[1] eq "proxmox-clone-vm-example"')"
qm agent $vm_id ping
qm guest exec $vm_id -- ipconfig /all
qm guest exec $vm_id -- pwsh.exe -Command Get-Service cloudbase-init
exit
```
