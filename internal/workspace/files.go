package workspace

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/pkg/sftp"
)

const (
	maxEditBytes                 = 1024 * 1024
	maxTransferBytes       int64 = 2 * 1024 * 1024 * 1024
	maxConcurrentTransfers       = 2
	maxQueuedTransfers           = 16
	maxRetainedTransfers         = 20
)

type RemoteFile struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Mode      string `json:"mode"`
	Directory bool   `json:"directory"`
	Link      bool   `json:"link"`
	Modified  string `json:"modified"`
}

type RemoteListing struct {
	Path  string       `json:"path"`
	Files []RemoteFile `json:"files"`
}

type FileMetadata struct {
	Editable          bool     `json:"editable"`
	EditBlockedReason string   `json:"editBlockedReason"`
	MetadataVerified  bool     `json:"metadataVerified"`
	HardLinks         int      `json:"hardLinks"`
	UID               uint32   `json:"uid"`
	GID               uint32   `json:"gid"`
	Mode              string   `json:"mode"`
	HasACL            bool     `json:"hasAcl"`
	HasXattr          bool     `json:"hasXattr"`
	Immutable         bool     `json:"immutable"`
	Warnings          []string `json:"warnings"`
}

type RemoteDocument struct {
	Text     string       `json:"text"`
	Revision string       `json:"revision"`
	Metadata FileMetadata `json:"metadata"`
}

type TransferInfo struct {
	ID         string `json:"id"`
	HostID     string `json:"hostId"`
	Direction  string `json:"direction"`
	LocalPath  string `json:"localPath"`
	RemotePath string `json:"remotePath"`
	Bytes      int64  `json:"bytes"`
	TotalBytes int64  `json:"totalBytes"`
	Status     string `json:"status"`
	Error      string `json:"error"`
	StartedAt  string `json:"startedAt"`
	FinishedAt string `json:"finishedAt"`
}

type transferEntry struct {
	info   TransferInfo
	bytes  atomic.Int64
	cancel context.CancelFunc
}

func remotePath(p string) (string, error) {
	if !strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\x00\r\n") {
		return "", errors.New("absolute remote path required")
	}
	return path.Clean(p), nil
}

func (s *Service) withSFTP(id, secret string, timeout time.Duration, fn func(*sftp.Client) error) error {
	return s.withSFTPContext(context.Background(), id, secret, timeout, fn)
}

func (s *Service) withSFTPContext(parent context.Context, id, secret string, timeout time.Duration, fn func(*sftp.Client) error) error {
	h, err := s.host(id)
	if err != nil {
		return err
	}
	c, err := connect(h, secret)
	if err != nil {
		return err
	}
	defer c.Close()

	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	done := make(chan struct{})
	go func() {
		select {
		case <-done:
			return
		case <-ctx.Done():
			_ = c.Close()
		}
	}()
	defer close(done)

	fs, err := sftp.NewClient(c)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	defer fs.Close()
	err = fn(fs)
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (s *Service) ListFiles(id, secret, dir string) (result RemoteListing, err error) {
	err = s.withSFTP(id, secret, 45*time.Second, func(fs *sftp.Client) error {
		if dir == "" {
			var e error
			dir, e = fs.Getwd()
			if e != nil {
				return e
			}
		}
		p, e := remotePath(dir)
		if e != nil {
			return e
		}
		files, e := fs.ReadDir(p)
		if e != nil {
			return e
		}
		if len(files) > 20000 {
			return errors.New("directory exceeds 20000 entries")
		}
		result = RemoteListing{Path: p, Files: []RemoteFile{}}
		for _, v := range files {
			result.Files = append(result.Files, RemoteFile{
				Name:      v.Name(),
				Path:      path.Join(p, v.Name()),
				Size:      v.Size(),
				Mode:      v.Mode().String(),
				Directory: v.IsDir(),
				Link:      v.Mode()&os.ModeSymlink != 0,
				Modified:  v.ModTime().Format(time.RFC3339),
			})
		}
		sort.Slice(result.Files, func(i, j int) bool {
			a, b := result.Files[i], result.Files[j]
			if a.Directory != b.Directory {
				return a.Directory
			}
			return a.Name < b.Name
		})
		return nil
	})
	return
}

func parseMetadataProbe(raw string, info os.FileInfo) FileMetadata {
	meta := FileMetadata{
		Editable:         true,
		MetadataVerified: true,
		HardLinks:        1,
		Mode:             fmt.Sprintf("%04o", info.Mode().Perm()),
		Warnings:         []string{},
	}
	if st, ok := info.Sys().(*sftp.FileStat); ok {
		meta.UID = st.UID
		meta.GID = st.GID
	}
	if info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		meta.Editable = false
		meta.EditBlockedReason = "File has setuid, setgid, or sticky permissions; editing is disabled to protect special modes."
	}

	sections := map[string][]string{}
	cur := ""
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		switch trimmed {
		case "__STAT__", "__LS__", "__ACL__", "__XATTR__", "__ATTR__":
			cur = trimmed
			sections[cur] = []string{}
			continue
		}
		if cur != "" && trimmed != "" {
			sections[cur] = append(sections[cur], trimmed)
		}
	}

	if lines := sections["__STAT__"]; len(lines) > 0 {
		fields := strings.Fields(lines[0])
		if len(fields) >= 4 {
			if links, err := strconv.Atoi(fields[0]); err == nil {
				meta.HardLinks = links
				if links > 1 {
					meta.Editable = false
					meta.EditBlockedReason = fmt.Sprintf("File has %d hard links; atomic replacement would break link sharing.", links)
				}
			}
			if uid, err := strconv.ParseUint(fields[1], 10, 32); err == nil {
				meta.UID = uint32(uid)
			}
			if gid, err := strconv.ParseUint(fields[2], 10, 32); err == nil {
				meta.GID = uint32(gid)
			}
			meta.Mode = fields[3]
		}
	} else {
		meta.MetadataVerified = false
		meta.Warnings = append(meta.Warnings, "Could not read stat metadata (hard link count unverified).")
	}

	if lines := sections["__LS__"]; len(lines) > 0 {
		modeStr := lines[0]
		if strings.HasSuffix(modeStr, "+") {
			meta.HasACL = true
			meta.Editable = false
			meta.EditBlockedReason = "File has extended POSIX ACLs; editing is disabled because atomic replacement cannot preserve ACLs."
		} else if strings.HasSuffix(modeStr, ".") {
			meta.HasXattr = true
			meta.Editable = false
			meta.EditBlockedReason = "File has an SELinux security context or extended attribute; editing is disabled to preserve metadata."
		}
	}

	if aclLines := sections["__ACL__"]; len(aclLines) > 0 {
		if aclLines[0] == "TOOL_MISSING" {
			meta.MetadataVerified = false
			meta.Warnings = append(meta.Warnings, "Server lacks getfacl; extended POSIX ACLs could not be fully verified.")
		} else {
			for _, line := range aclLines {
				if strings.HasPrefix(line, "#") {
					continue
				}
				if strings.HasPrefix(line, "default:") ||
					strings.HasPrefix(line, "mask:") ||
					(strings.HasPrefix(line, "user:") && !strings.HasPrefix(line, "user::")) ||
					(strings.HasPrefix(line, "group:") && !strings.HasPrefix(line, "group::")) {
					meta.HasACL = true
					meta.Editable = false
					meta.EditBlockedReason = "File has extended POSIX ACLs; editing is disabled because atomic replacement cannot preserve ACLs."
					break
				}
			}
		}
	}

	if xattrLines := sections["__XATTR__"]; len(xattrLines) > 0 {
		if xattrLines[0] == "TOOL_MISSING" {
			meta.MetadataVerified = false
			meta.Warnings = append(meta.Warnings, "Server lacks getfattr/python3 listxattr; extended attributes could not be fully verified.")
		} else if xattrLines[0] == "OK_EMPTY" {
			// Explicitly verified no xattrs present.
		} else {
			for _, line := range xattrLines {
				if strings.HasPrefix(line, "#") || line == "" {
					continue
				}
				meta.HasXattr = true
				meta.Editable = false
				meta.EditBlockedReason = "File has extended attributes (xattr); editing is disabled because atomic replacement cannot preserve them."
				break
			}
		}
	}

	if attrLines := sections["__ATTR__"]; len(attrLines) > 0 && attrLines[0] != "TOOL_MISSING" {
		fields := strings.Fields(attrLines[0])
		if len(fields) > 0 {
			flags := fields[0]
			if strings.ContainsAny(flags, "ia") {
				meta.Immutable = true
				meta.Editable = false
				meta.EditBlockedReason = "File has immutable or append-only attribute; editing is disabled."
			}
		}
	}

	return meta
}

func (s *Service) inspectRemoteMetadata(id, secret, p string, info os.FileInfo) FileMetadata {
	qp := quote(p)
	probe := strings.Join([]string{
		"printf '__STAT__\\n'",
		"stat -c '%h %u %g %a' -- " + qp + " 2>/dev/null || true",
		"printf '__LS__\\n'",
		"ls -ld -- " + qp + " 2>/dev/null | awk '{print $1}' || true",
		"printf '__ACL__\\n'",
		"if command -v getfacl >/dev/null 2>&1; then getfacl -cp -- " + qp + " 2>/dev/null || true; else printf 'TOOL_MISSING\\n'; fi",
		"printf '__XATTR__\\n'",
		"if command -v getfattr >/dev/null 2>&1; then out=$(getfattr -m - -- " + qp + " 2>/dev/null || true); if [ -n \"$out\" ]; then printf '%s\\n' \"$out\"; else printf 'OK_EMPTY\\n'; fi; elif command -v python3 >/dev/null 2>&1; then python3 -c 'import os,sys; xs=os.listxattr(sys.argv[1]); print(\"\\n\".join(xs) if xs else \"OK_EMPTY\")' " + qp + " 2>/dev/null || printf 'TOOL_MISSING\\n'; else printf 'TOOL_MISSING\\n'; fi",
		"printf '__ATTR__\\n'",
		"if command -v lsattr >/dev/null 2>&1; then lsattr -d -- " + qp + " 2>/dev/null || true; else printf 'TOOL_MISSING\\n'; fi",
	}, "; ")
	raw, err := s.runTimed(id, secret, probe, 20*time.Second)
	if err != nil {
		return FileMetadata{
			Editable:         info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) == 0,
			MetadataVerified: false,
			HardLinks:        1,
			Mode:             fmt.Sprintf("%04o", info.Mode().Perm()),
			Warnings:         []string{"Metadata probe failed (" + truncateUTF8(err.Error(), 120) + "); verify ACLs/xattrs manually before saving."},
		}
	}
	return parseMetadataProbe(raw, info)
}

func (s *Service) ReadRemoteFile(id, secret, p string) (doc RemoteDocument, err error) {
	p, err = remotePath(p)
	if err != nil {
		return
	}
	var info os.FileInfo
	err = s.withSFTP(id, secret, 45*time.Second, func(fs *sftp.Client) error {
		b, st, e := readSmall(fs, p)
		if e != nil {
			return e
		}
		if !utf8.Valid(b) || strings.ContainsRune(string(b), 0) {
			return errors.New("binary file cannot be edited")
		}
		if _, ok := fs.HasExtension("posix-rename@openssh.com"); !ok {
			doc.Metadata.EditBlockedReason = "Server lacks posix-rename@openssh.com atomic replacement support."
		}
		info = st
		doc.Text = string(b)
		doc.Revision = digest(b)
		return nil
	})
	if err != nil {
		return
	}
	noPosixRename := doc.Metadata.EditBlockedReason != ""
	doc.Metadata = s.inspectRemoteMetadata(id, secret, p, info)
	if noPosixRename && doc.Metadata.Editable {
		doc.Metadata.Editable = false
		doc.Metadata.EditBlockedReason = "Server lacks posix-rename@openssh.com atomic replacement support."
	}
	return
}

func digest(b []byte) string {
	v := sha256.Sum256(b)
	return hex.EncodeToString(v[:])
}

func readSmall(fs *sftp.Client, p string) ([]byte, os.FileInfo, error) {
	info, e := fs.Lstat(p)
	if e != nil {
		return nil, nil, e
	}
	if !info.Mode().IsRegular() || info.Size() > maxEditBytes {
		return nil, nil, errors.New("regular file up to 1 MiB required")
	}
	f, e := fs.Open(p)
	if e != nil {
		return nil, nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, maxEditBytes+1))
	if e != nil {
		return nil, nil, e
	}
	if len(b) > maxEditBytes {
		return nil, nil, errors.New("file too large")
	}
	return b, info, nil
}

func (s *Service) SaveRemoteFile(id, secret, p, revision, text string) (string, error) {
	p, err := remotePath(p)
	if err != nil {
		return "", err
	}
	if len(text) > maxEditBytes || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return "", errors.New("invalid text")
	}

	var preInfo os.FileInfo
	err = s.withSFTP(id, secret, 45*time.Second, func(fs *sftp.Client) error {
		old, info, e := readSmall(fs, p)
		if e != nil {
			return e
		}
		if digest(old) != revision {
			return errors.New("file changed remotely; reload before saving")
		}
		if _, ok := fs.HasExtension("posix-rename@openssh.com"); !ok {
			return errors.New("server lacks atomic replacement support")
		}
		if info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
			return errors.New("refusing to edit file with special permission bits")
		}
		preInfo = info
		return nil
	})
	if err != nil {
		return "", err
	}

	meta := s.inspectRemoteMetadata(id, secret, p, preInfo)
	if !meta.Editable {
		if meta.EditBlockedReason != "" {
			return "", errors.New(meta.EditBlockedReason)
		}
		return "", errors.New("remote file metadata cannot be preserved safely")
	}

	err = s.withSFTP(id, secret, 45*time.Second, func(fs *sftp.Client) error {
		old, info, e := readSmall(fs, p)
		if e != nil {
			return e
		}
		if digest(old) != revision {
			return errors.New("file changed remotely; reload before saving")
		}
		var random [12]byte
		if _, e = rand.Read(random[:]); e != nil {
			return e
		}
		tmp := path.Join(path.Dir(p), ".termigo-"+hex.EncodeToString(random[:]))
		f, e := fs.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
		if e != nil {
			return e
		}
		renamed := false
		defer func() {
			if !renamed {
				_ = fs.Remove(tmp)
			}
		}()
		// Lock down temp file permissions before writing contents so secrets are never exposed via umask.
		if e = fs.Chmod(tmp, 0600); e != nil {
			_ = f.Close()
			return e
		}
		n, e := io.WriteString(f, text)
		if e == nil && n != len(text) {
			e = io.ErrShortWrite
		}
		closeErr := f.Close()
		if e == nil {
			e = closeErr
		}
		if e != nil {
			return e
		}
		if e = fs.Chmod(tmp, info.Mode().Perm()); e != nil {
			return e
		}
		replacement, e := fs.Stat(tmp)
		if e != nil {
			return e
		}
		oldStat, ok := info.Sys().(*sftp.FileStat)
		newStat, ok2 := replacement.Sys().(*sftp.FileStat)
		if !ok || !ok2 || oldStat.UID != newStat.UID || oldStat.GID != newStat.GID || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
			return errors.New("replacement would alter ownership or special permissions")
		}
		current, _, e := readSmall(fs, p)
		if e != nil {
			return e
		}
		if digest(current) != revision {
			return errors.New("file changed while saving")
		}
		if e = fs.PosixRename(tmp, p); e != nil {
			return e
		}
		renamed = true
		return nil
	})
	if err != nil {
		return "", err
	}
	return digest([]byte(text)), nil
}

func (s *Service) MakeRemoteDirectory(id, secret, p string) error {
	p, e := remotePath(p)
	if e != nil {
		return e
	}
	return s.withSFTP(id, secret, 45*time.Second, func(fs *sftp.Client) error { return fs.Mkdir(p) })
}

func (s *Service) RenameRemoteFile(id, secret, oldPath, newPath string) error {
	oldClean, err := remotePath(oldPath)
	if err != nil {
		return err
	}
	newClean, err := remotePath(newPath)
	if err != nil {
		return err
	}
	if oldClean == newClean {
		return errors.New("source and destination paths are identical")
	}
	return s.withSFTP(id, secret, 45*time.Second, func(fs *sftp.Client) error {
		srcInfo, e := fs.Lstat(oldClean)
		if e != nil {
			return e
		}
		if _, e = fs.Lstat(newClean); e == nil {
			return errors.New("destination already exists; refusing to overwrite")
		} else if !errors.Is(e, os.ErrNotExist) {
			return e
		}
		// Prefer atomic non-clobber hardlink + unlink for regular files when supported.
		if srcInfo.Mode().IsRegular() {
			if _, ok := fs.HasExtension("hardlink@openssh.com"); ok {
				if e = fs.Link(oldClean, newClean); e == nil {
					if rmErr := fs.Remove(oldClean); rmErr != nil {
						return fmt.Errorf("linked %s to %s, but failed to remove original: %w", oldClean, newClean, rmErr)
					}
					return nil
				}
				if errors.Is(e, os.ErrExist) {
					return errors.New("destination already exists; refusing to overwrite")
				}
			}
		}
		return fs.Rename(oldClean, newClean)
	})
}

func copyLimited(dst io.Writer, src io.Reader) (int64, error) {
	return copyLimitedProgress(dst, src, nil)
}

func copyLimitedProgress(dst io.Writer, src io.Reader, onBytes func(int64)) (int64, error) {
	buf := make([]byte, 64*1024)
	var total int64
	limited := io.LimitReader(src, maxTransferBytes+1)
	for {
		nr, rerr := limited.Read(buf)
		if nr > 0 {
			nw, werr := dst.Write(buf[:nr])
			total += int64(nw)
			if onBytes != nil && nw > 0 {
				onBytes(int64(nw))
			}
			if werr != nil {
				return total, werr
			}
			if nw != nr {
				return total, io.ErrShortWrite
			}
			if total > maxTransferBytes {
				return total, errors.New("transfer exceeds 2 GiB limit")
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			return total, rerr
		}
	}
	return total, nil
}

func (s *Service) uploadWithContext(ctx context.Context, id, secret, local, remote string, onBytes func(int64)) (int64, error) {
	if !filepath.IsAbs(local) {
		return 0, errors.New("absolute local file path required")
	}
	remote, e := remotePath(remote)
	if e != nil {
		return 0, e
	}
	f, e := os.Open(local)
	if e != nil {
		return 0, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		return 0, e
	}
	if !info.Mode().IsRegular() || info.Size() > maxTransferBytes {
		return 0, errors.New("regular local file up to 2 GiB required")
	}
	var n int64
	e = s.withSFTPContext(ctx, id, secret, 10*time.Minute, func(fs *sftp.Client) error {
		out, e := fs.OpenFile(remote, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
		if e != nil {
			return e
		}
		if e = fs.Chmod(remote, 0600); e != nil {
			_ = out.Close()
			_ = fs.Remove(remote)
			return e
		}
		n, e = copyLimitedProgress(out, f, onBytes)
		closeErr := out.Close()
		if e == nil {
			e = closeErr
		}
		if e != nil {
			if cleanup := fs.Remove(remote); cleanup != nil {
				return fmt.Errorf("%w; partial remote file may remain: %v", e, cleanup)
			}
		}
		return e
	})
	return n, e
}

func (s *Service) downloadWithContext(ctx context.Context, id, secret, remote, local string, onTotal func(int64), onBytes func(int64)) (int64, error) {
	if !filepath.IsAbs(local) {
		return 0, errors.New("absolute local file path required")
	}
	remote, e := remotePath(remote)
	if e != nil {
		return 0, e
	}
	var n int64
	e = s.withSFTPContext(ctx, id, secret, 10*time.Minute, func(fs *sftp.Client) error {
		info, e := fs.Lstat(remote)
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() || info.Size() > maxTransferBytes {
			return errors.New("regular remote file up to 2 GiB required")
		}
		if onTotal != nil {
			onTotal(info.Size())
		}
		in, e := fs.Open(remote)
		if e != nil {
			return e
		}
		defer in.Close()
		out, e := os.OpenFile(local, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		n, e = copyLimitedProgress(out, in, onBytes)
		closeErr := out.Close()
		if e == nil {
			e = closeErr
		}
		if e != nil {
			_ = os.Remove(local)
		}
		return e
	})
	return n, e
}

func (s *Service) UploadFile(id, secret, local, remote string) (int64, error) {
	return s.uploadWithContext(context.Background(), id, secret, local, remote, nil)
}

func (s *Service) DownloadFile(id, secret, remote, local string) (int64, error) {
	return s.downloadWithContext(context.Background(), id, secret, remote, local, nil, nil)
}

func (s *Service) StartUpload(id, secret, local, remote string) (TransferInfo, error) {
	if !filepath.IsAbs(local) {
		return TransferInfo{}, errors.New("absolute local file path required")
	}
	cleanRemote, err := remotePath(remote)
	if err != nil {
		return TransferInfo{}, err
	}
	info, err := os.Stat(local)
	if err != nil {
		return TransferInfo{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxTransferBytes {
		return TransferInfo{}, errors.New("regular local file up to 2 GiB required")
	}
	if _, err := s.host(id); err != nil {
		return TransferInfo{}, err
	}
	return s.enqueueTransfer(id, "upload", local, cleanRemote, info.Size(), func(ctx context.Context, entry *transferEntry) (int64, error) {
		return s.uploadWithContext(ctx, id, secret, local, cleanRemote, func(n int64) { entry.bytes.Add(n) })
	})
}

func (s *Service) StartDownload(id, secret, remote, local string) (TransferInfo, error) {
	if !filepath.IsAbs(local) {
		return TransferInfo{}, errors.New("absolute local file path required")
	}
	cleanRemote, err := remotePath(remote)
	if err != nil {
		return TransferInfo{}, err
	}
	if _, err := s.host(id); err != nil {
		return TransferInfo{}, err
	}
	return s.enqueueTransfer(id, "download", local, cleanRemote, 0, func(ctx context.Context, entry *transferEntry) (int64, error) {
		return s.downloadWithContext(ctx, id, secret, cleanRemote, local,
			func(total int64) {
				s.transfersMu.Lock()
				entry.info.TotalBytes = total
				s.transfersMu.Unlock()
			},
			func(n int64) { entry.bytes.Add(n) },
		)
	})
}

func (s *Service) enqueueTransfer(hostID, direction, local, remote string, total int64, run func(context.Context, *transferEntry) (int64, error)) (TransferInfo, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return TransferInfo{}, err
	}
	tid := hex.EncodeToString(raw[:])
	ctx, cancel := context.WithCancel(context.Background())
	entry := &transferEntry{
		info: TransferInfo{
			ID:         tid,
			HostID:     hostID,
			Direction:  direction,
			LocalPath:  local,
			RemotePath: remote,
			TotalBytes: total,
			Status:     "queued",
			StartedAt:  time.Now().UTC().Format(time.RFC3339),
		},
		cancel: cancel,
	}

	s.transfersMu.Lock()
	if s.transfersClosing {
		s.transfersMu.Unlock()
		cancel()
		return TransferInfo{}, errors.New("application is closing")
	}
	activeCount := 0
	for _, t := range s.transfers {
		if t.info.Status == "queued" || t.info.Status == "running" {
			activeCount++
		}
	}
	if activeCount >= maxQueuedTransfers {
		s.transfersMu.Unlock()
		cancel()
		return TransferInfo{}, errors.New("transfer queue is full (max 16)")
	}
	s.transfers[tid] = entry
	s.transfersOrder = append(s.transfersOrder, tid)
	s.pruneTransfersLocked()
	snapshot := entry.info
	s.transfersMu.Unlock()

	go func() {
		defer cancel()
		select {
		case s.transferSem <- struct{}{}:
			defer func() { <-s.transferSem }()
		case <-ctx.Done():
			s.finishTransfer(entry, ctx.Err(), 0)
			return
		}
		s.transfersMu.Lock()
		if entry.info.Status == "cancelled" || ctx.Err() != nil {
			s.transfersMu.Unlock()
			s.finishTransfer(entry, context.Canceled, 0)
			return
		}
		entry.info.Status = "running"
		s.transfersMu.Unlock()

		n, err := run(ctx, entry)
		s.finishTransfer(entry, err, n)
	}()
	return snapshot, nil
}

func (s *Service) finishTransfer(entry *transferEntry, err error, n int64) {
	s.transfersMu.Lock()
	defer s.transfersMu.Unlock()
	entry.info.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	if n > entry.bytes.Load() {
		entry.bytes.Store(n)
	}
	entry.info.Bytes = entry.bytes.Load()
	switch {
	case entry.info.Status == "cancelled" || errors.Is(err, context.Canceled):
		entry.info.Status = "cancelled"
		entry.info.Error = "Cancelled"
	case err != nil:
		entry.info.Status = "failed"
		entry.info.Error = truncateUTF8(err.Error(), 512)
	default:
		entry.info.Status = "completed"
		if entry.info.TotalBytes == 0 {
			entry.info.TotalBytes = entry.info.Bytes
		}
	}
	s.pruneTransfersLocked()
}

func (s *Service) pruneTransfersLocked() {
	done := 0
	for i := len(s.transfersOrder) - 1; i >= 0; i-- {
		t := s.transfers[s.transfersOrder[i]]
		if t == nil {
			continue
		}
		if t.info.Status != "queued" && t.info.Status != "running" {
			done++
			if done > maxRetainedTransfers {
				delete(s.transfers, s.transfersOrder[i])
			}
		}
	}
	kept := s.transfersOrder[:0]
	for _, id := range s.transfersOrder {
		if s.transfers[id] != nil {
			kept = append(kept, id)
		}
	}
	s.transfersOrder = kept
}

func (s *Service) Transfers() []TransferInfo {
	s.transfersMu.Lock()
	defer s.transfersMu.Unlock()
	out := make([]TransferInfo, 0, len(s.transfersOrder))
	for i := len(s.transfersOrder) - 1; i >= 0; i-- {
		entry := s.transfers[s.transfersOrder[i]]
		if entry == nil {
			continue
		}
		cp := entry.info
		cp.Bytes = entry.bytes.Load()
		out = append(out, cp)
	}
	return out
}

func (s *Service) CancelTransfer(id string) error {
	s.transfersMu.Lock()
	entry := s.transfers[id]
	if entry == nil {
		s.transfersMu.Unlock()
		return errors.New("transfer not found")
	}
	if entry.info.Status != "queued" && entry.info.Status != "running" {
		s.transfersMu.Unlock()
		return errors.New("transfer is no longer active")
	}
	entry.info.Status = "cancelled"
	cancel := entry.cancel
	s.transfersMu.Unlock()
	cancel()
	return nil
}

func (s *Service) ClearCompletedTransfers() {
	s.transfersMu.Lock()
	defer s.transfersMu.Unlock()
	kept := s.transfersOrder[:0]
	for _, id := range s.transfersOrder {
		entry := s.transfers[id]
		if entry != nil && (entry.info.Status == "queued" || entry.info.Status == "running") {
			kept = append(kept, id)
		} else {
			delete(s.transfers, id)
		}
	}
	s.transfersOrder = kept
}

func (s *Service) stopHostTransfers(hostID string) {
	s.transfersMu.Lock()
	var cancels []context.CancelFunc
	for _, entry := range s.transfers {
		if entry.info.HostID == hostID && (entry.info.Status == "queued" || entry.info.Status == "running") {
			entry.info.Status = "cancelled"
			cancels = append(cancels, entry.cancel)
		}
	}
	s.transfersMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

func (s *Service) closeTransfers() {
	s.transfersMu.Lock()
	s.transfersClosing = true
	var cancels []context.CancelFunc
	for _, entry := range s.transfers {
		if entry.info.Status == "queued" || entry.info.Status == "running" {
			entry.info.Status = "cancelled"
			cancels = append(cancels, entry.cancel)
		}
	}
	s.transfersMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

func (s *Service) PickLocalFile(title string) (string, error) {
	if s.dialogs.PickOpenFile == nil {
		return "", errors.New("native file picker is unavailable in this mode; enter an absolute path")
	}
	return s.dialogs.PickOpenFile(title)
}

func (s *Service) PickSaveFile(title, defaultName string) (string, error) {
	if s.dialogs.PickSaveFile == nil {
		return "", errors.New("native save dialog is unavailable in this mode; enter an absolute path")
	}
	return s.dialogs.PickSaveFile(title, defaultName)
}
