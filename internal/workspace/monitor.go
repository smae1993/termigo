package workspace

// A read-only Linux host snapshot. Missing commands are reported by the shell.
func (s *Service) HostOverview(id, secret string) (string, error) {
	return s.run(id, secret, "printf 'HOST\\n'; hostname; printf '\\nKERNEL\\n'; uname -srmo; printf '\\nUPTIME & LOAD\\n'; uptime; printf '\\nMEMORY\\n'; free -h; printf '\\nFILESYSTEMS\\n'; df -h -x tmpfs -x devtmpfs; printf '\\nTOP PROCESSES\\n'; ps -eo pid,user,pcpu,pmem,comm --sort=-pcpu | head -n 16; printf '\\nDOCKER\\n'; docker version --format '{{.Server.Version}}' 2>&1")
}
