package claudecli

import (
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

// runTree runs cmd so that every process it starts ends with the call:
// when the context is cancelled, and when cmd itself exits. Killing only
// the direct child would let a grandchild keep working, and keep the
// output pipes open, after the caller has moved on.
//
// The processes are tied together with a job object that kills its
// members when its last handle closes.
func runTree(cmd *exec.Cmd) error {
	job, err := newKillOnCloseJob()
	if err != nil {
		return cmd.Run() // no job: the direct child is still killed
	}
	defer windows.CloseHandle(job)

	cmd.Cancel = func() error {
		_ = windows.TerminateJobObject(job, 1)
		return cmd.Process.Kill()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	const access = windows.PROCESS_SET_QUOTA | windows.PROCESS_TERMINATE
	if proc, err := windows.OpenProcess(access, false, uint32(cmd.Process.Pid)); err == nil {
		// A failure here leaves the child outside the job, where
		// Cancel still kills it directly.
		_ = windows.AssignProcessToJobObject(job, proc)
		_ = windows.CloseHandle(proc)
	}
	return cmd.Wait()
}

func newKillOnCloseJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}
