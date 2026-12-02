# Empty Debian test VM. `vagrant up` provisions nothing.
#
#   vagrant up                                   # empty Debian 13
#   vagrant provision --provision-with playbook  # run 1: installs Ansible in the VM, applies site.yml
#   vagrant provision --provision-with playbook  # run 2: expect changed=0
#   open http://localhost:8080                   # dashboard from the Mac
#   vagrant destroy -f && vagrant up             # back to empty
#
# Box has arm64 + amd64 builds for virtualbox, vmware_desktop and parallels.
Vagrant.configure("2") do |config|
  config.vm.box = "bento/debian-13"
  config.vm.hostname = "dashboard-vm"

  config.vm.network "forwarded_port", guest: 80, host: 8080, host_ip: "127.0.0.1"

  # Project is available inside the VM at /vagrant.
  config.vm.synced_folder ".", "/vagrant"

  config.vm.provider "virtualbox" do |vb|
    vb.memory = 1024
    vb.cpus = 2
  end
  config.vm.provider "vmware_desktop" do |v|
    v.vmx["memsize"] = "1024"
    v.vmx["numvcpus"] = "2"
  end
  config.vm.provider "parallels" do |prl|
    prl.memory = 1024
    prl.cpus = 2
  end

  # Opt-in: mirrors the final run (Ansible on the target itself, connection=local).
  config.vm.provision "playbook", type: "ansible_local", run: "never" do |a|
    a.provisioning_path = "/vagrant/ansible"
    a.playbook = "site.yml"
    a.inventory_path = "inventory.ini"
    a.limit = "all"
    a.install_mode = "default"   # apt package from Debian
  end
end
