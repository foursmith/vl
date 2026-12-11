package files

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fileRenameInfo holds FILE_RENAME_INFORMATION and space for a full filename.
type fileRenameInfo struct {
	replaceIfExists byte
	directory       windows.Handle
	nameBytes       uint32
	name            [windows.MAX_PATH]uint16
}

func renameExclusive(parent *os.File, oldName, newName string) error {
	source, err := windows.NewNTUnicodeString(oldName)
	if err != nil {
		return err
	}
	target, err := windows.UTF16FromString(newName)
	if err != nil {
		return err
	}
	var info fileRenameInfo
	if len(target) > len(info.name) {
		return windows.ERROR_FILENAME_EXCED_RANGE
	}
	dir := windows.Handle(parent.Fd())
	attrs := windows.OBJECT_ATTRIBUTES{
		RootDirectory: dir,
		ObjectName:    source,
	}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var handle windows.Handle
	var status windows.IO_STATUS_BLOCK
	if err := windows.NtCreateFile(&handle, windows.DELETE|windows.SYNCHRONIZE, &attrs, &status, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN,
		windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0); err != nil {
		if code, ok := err.(windows.NTStatus); ok {
			return code.Errno()
		}
		return err
	}
	defer windows.CloseHandle(handle)

	// A simple target name with a null directory applies in the source's parent.
	info.nameBytes = uint32((len(target) - 1) * 2)
	copy(info.name[:], target)
	err = windows.NtSetInformationFile(handle, &status, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), windows.FileRenameInformation)
	if code, ok := err.(windows.NTStatus); ok {
		return code.Errno()
	}
	return err
}
