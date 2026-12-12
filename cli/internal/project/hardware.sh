echo '== meminfo'
cat /proc/meminfo
echo '== cpus'
lscpu -p=CPU,CORE
echo '== drives'
lsblk -dbJ -e 1,7,11 -o NAME,SIZE,ROTA,MODEL,TYPE,TRAN
echo '== by-id'
for l in /dev/disk/by-id/*; do
  case ${l##*/} in *-part* | wwn-* | scsi-* | dm-* | md-* | lvm-* | nvme-eui.* | nvme-nvme.* | *_[0-9]) continue ;; esac
  printf '%s %s\n' "${l##*/}" "$(basename "$(readlink -f "$l")")"
done
echo '== route'
ip -j route show default
echo '== links'
ip -j link show
