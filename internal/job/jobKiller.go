package job

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"text/tabwriter"
)

type JobKiller struct {
	Jobs []*Job
}

func (jobKiller *JobKiller) PauseAll() {
	for i := 0; i < len(jobKiller.Jobs); i++ {
		if !jobKiller.Jobs[i].GetPause() {
			jobKiller.Jobs[i].SetPause(true)
		}
	}
}

func (jobKiller *JobKiller) Pause(jobName string) {
	for i := 0; i < len(jobKiller.Jobs); i++ {
		if !jobKiller.Jobs[i].GetPause() && jobKiller.Jobs[i].Name == jobName {
			jobKiller.Jobs[i].SetPause(true)
			break
		}
	}
}

func (jobKiller *JobKiller) PauseGroup(groupName string) {
	for i := 0; i < len(jobKiller.Jobs); i++ {
		for _, b := range jobKiller.Jobs[i].Groups {
			if b == groupName {
				jobKiller.Jobs[i].SetPause(true)
				break
			}
		}
	}
}

func (jobKiller *JobKiller) UnpauseAll() {
	for i := 0; i < len(jobKiller.Jobs); i++ {
		if jobKiller.Jobs[i].GetPause() {
			jobKiller.Jobs[i].SetPause(false)
		}
	}
}

func (jobKiller *JobKiller) Unpause(jobName string) {
	for i := 0; i < len(jobKiller.Jobs); i++ {
		if jobKiller.Jobs[i].GetPause() && jobKiller.Jobs[i].Name == jobName {
			jobKiller.Jobs[i].SetPause(false)
			break
		}
	}
}

func (jobKiller *JobKiller) UnpauseGroup(groupName string) {
	for i := 0; i < len(jobKiller.Jobs); i++ {
		for _, b := range jobKiller.Jobs[i].Groups {
			if b == groupName {
				jobKiller.Jobs[i].SetPause(false)
				break
			}
		}
	}
}

func (jobKiller *JobKiller) KillAll() {
	for i := 0; i < len(jobKiller.Jobs); i++ {
		jobKiller.Jobs[i].SetStop(true)
		jobKiller.Jobs[i].OwnContextCancel() // fires cmd.Cancel -> killCommand if a command is running
		jobKiller.Jobs[i].SetStatus(STATUS_TERMINATED)
	}
}

func writeHeader(writer *tabwriter.Writer) {
	fmt.Fprintf(
		writer,
		"%v\t%v\t%v\t%v\t%v\t%v\t%v\t%v\t%v\t%v\t%v\n",
		"Job",
		"Status",
		"PID",
		"User",
		"Container",
		"Groups",
		"Queue",
		"Messages",
		"Sleep",
		"Last Exec",
		"Last Exit",
	)
}

func writeJobStatus(writer *tabwriter.Writer, jobStatus map[string]interface{}) {
	fmt.Fprintf(
		writer,
		"%v\t%v\t%v\t%v\t%v\t%v\t%v\t%v\t%v\t%v\t%v\n",
		jobStatus["Name"],
		jobStatus["Status"],
		jobStatus["PID"],
		jobStatus["User"],
		jobStatus["Container"],
		jobStatus["Groups"],
		jobStatus["Queue"],
		jobStatus["Messages"],
		jobStatus["CurrentSleep"],
		jobStatus["LastExec"],
		jobStatus["LastExit"],
	)
}

func (jobKiller *JobKiller) ReturnStatus() string {
	var b bytes.Buffer
	writer := tabwriter.NewWriter(&b, 10, 0, 2, ' ', tabwriter.Debug)
	writeHeader(writer)
	for i := 0; i < len(jobKiller.Jobs); i++ {
		job := jobKiller.Jobs[i]
		jobStatus := job.getStatus()
		writeJobStatus(writer, jobStatus)
	}
	writer.Flush()
	return b.String()
}

func (jobKiller *JobKiller) ReturnStatusOf(jobName string) string {
	var b bytes.Buffer
	writer := tabwriter.NewWriter(&b, 10, 0, 2, ' ', tabwriter.Debug)
	writeHeader(writer)
	found := false
	for i := 0; i < len(jobKiller.Jobs); i++ {
		job := jobKiller.Jobs[i]
		if job.Name == jobName {
			found = true
			jobStatus := job.getStatus()
			writeJobStatus(writer, jobStatus)
			break
		}
	}

	if found {
		writer.Flush()
		return b.String()
	}
	return fmt.Sprintf("Can't find job called %v\n", jobName)
}

func (jobKiller *JobKiller) FindJobByName(jobName string) (*Job, error) {
	found := false
	var jobToReturn *Job
	for i := 0; i < len(jobKiller.Jobs); i++ {
		job := jobKiller.Jobs[i]
		if job.Name == jobName {
			found = true
			jobToReturn = job
			break
		}
	}

	if found {
		return jobToReturn, nil
	}
	return nil, errors.New("Cannot find job with provided name")
}

func killProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}

	err := syscall.Kill(
		-cmd.Process.Pid,
		syscall.SIGKILL,
	)
	if err == syscall.ESRCH {
		return nil
	}
	return err
}

