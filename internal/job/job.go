package job

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"gormq-supervisor/internal/connection"
	"gormq-supervisor/internal/logger"
	"gormq-supervisor/internal/rabbitmq"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Job struct {
	Name              string   `json:"name"`
	Groups            []string `json:"groups"`
	SleepTime         int      `json:"sleep_time"`
	SleepIncrement    int      `json:"sleep_increment"`
	MaxSleep          int      `json:"max_sleep"`
	MinMessages       int      `json:"min_messages"`
	Messages		  int
	WorkingDir        string   `json:"working_dir"`
	UserId            string   `json:"user"`
	Command           string   `json:"command"`
	Spawn             int      `json:"spawn"`
	ConnectionName    string   `json:"connection"`
	Queue             string   `json:"queue"`
	ErrorLogPath      string   `json:"error_log_path"`
	ErrorLogMaxKBSize float64  `json:"error_log_max_kb_size"`
	ErrorLogMaxFiles  int      `json:"error_log_max_files"`
	MaxExecution      int64    `json:"max_execution"`
	Container         string   `json:"container"`
	ContainerUser     string   `json:"container_user"`
	PID               int
	MainPid           int
	CurrentSleepTime  int
	ConnectionConfig  connection.ConnectionConfig
	CmdExecutable     *exec.Cmd
	Status            int16
	Stop              bool
	Pause             bool
	StartedAt         int64
	ExitCode		  int
	OwnContext        context.Context
	OwnContextCancel  context.CancelFunc
	Log               *logger.Logger
	mu                sync.RWMutex // protects concurrent access to mutable fields
	logMu             sync.Mutex
	TestMode          bool
}

const STATUS_SLEEP = 0
const STATUS_RUNNING = 1
const STATUS_PAUSED = 2
const STATUS_TERMINATED = 3

// Thread-safe getters and setters for mutable fields

func (job *Job) GetStatus() int16 {
	job.mu.RLock()
	defer job.mu.RUnlock()
	return job.Status
}

func (job *Job) SetStatus(status int16) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.Status = status
}

func (job *Job) GetPause() bool {
	job.mu.RLock()
	defer job.mu.RUnlock()
	return job.Pause
}

func (job *Job) SetPause(pause bool) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.Pause = pause
}

func (job *Job) GetStop() bool {
	job.mu.RLock()
	defer job.mu.RUnlock()
	return job.Stop
}

func (job *Job) SetStop(stop bool) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.Stop = stop
}

func (job *Job) GetPID() int {
	job.mu.RLock()
	defer job.mu.RUnlock()
	return job.PID
}

func (job *Job) SetPID(pid int) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.PID = pid
}

func (job *Job) GetCurrentSleepTime() int {
	job.mu.RLock()
	defer job.mu.RUnlock()
	return job.CurrentSleepTime
}

func (job *Job) SetCurrentSleepTime(sleepTime int) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.CurrentSleepTime = sleepTime
}

func (job *Job) GetStartedAt() int64 {
	job.mu.RLock()
	defer job.mu.RUnlock()
	return job.StartedAt
}

func (job *Job) SetStartedAt(startedAt int64) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.StartedAt = startedAt
}

func (job *Job) GetExitCode() int {
	job.mu.RLock()
	defer job.mu.RUnlock()
	return job.ExitCode
}

func (job *Job) SetExitCode(exitCode int) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.ExitCode = exitCode
}

func (job *Job) GetCmdExecutable() *exec.Cmd {
	job.mu.RLock()
	defer job.mu.RUnlock()
	return job.CmdExecutable
}

func (job *Job) SetCmdExecutable(cmd *exec.Cmd) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.CmdExecutable = cmd
}

func (job *Job) GetMinMessages() int {
	job.mu.RLock()
	defer job.mu.RUnlock()
	return job.MinMessages
}

func (job *Job) GetSleepTime() int {
	job.mu.RLock()
	defer job.mu.RUnlock()
	return job.SleepTime
}

func (job *Job) GetSleepIncrement() int {
	job.mu.RLock()
	defer job.mu.RUnlock()
	return job.SleepIncrement
}

func (job *Job) GetMaxSleep() int {
	job.mu.RLock()
	defer job.mu.RUnlock()
	return job.MaxSleep
}

func (job *Job) GetMaxExecution() int64 {
	job.mu.RLock()
	defer job.mu.RUnlock()
	return job.MaxExecution
}

func (job *Job) SetMinMessages(minMessages int) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.MinMessages = minMessages
}

func (job *Job) GetMessages() int {
	job.mu.RLock()
	defer job.mu.RUnlock()
	return job.Messages
}

func (job *Job) SetMessages(messages int) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.Messages = messages
}

func (job *Job) SetSleepTime(sleepTime int) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.SleepTime = sleepTime
}

func (job *Job) SetSleepIncrement(sleepIncrement int) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.SleepIncrement = sleepIncrement
}

func (job *Job) SetMaxSleep(maxSleep int) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.MaxSleep = maxSleep
}

func (job *Job) SetSpawn(spawn int) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.Spawn = spawn
}

func (job *Job) SetMaxExecution(maxExecution int64) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.MaxExecution = maxExecution
}

func (job *Job) GetContainer() string {
	job.mu.RLock()
	defer job.mu.RUnlock()
	return job.Container
}

func (job *Job) SetContainer(container string) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.Container = container
}

func (job *Job) getStatus() map[string]interface{} {
	job.mu.RLock()
	defer job.mu.RUnlock()
	statusContainer := make(map[string]interface{})
	statusContainer["Name"] = job.Name
	statusContainer["Status"] = job.getStatusNameLocked()
	statusContainer["PID"] = job.PID
	statusContainer["User"] = job.UserId
	if job.ContainerUser != "" && job.Container != "" {
		statusContainer["User"] = job.ContainerUser
	}
	statusContainer["Container"] = job.Container
	statusContainer["Groups"] = job.Groups
	statusContainer["Queue"] = job.Queue
	statusContainer["Messages"] = job.Messages
	statusContainer["CurrentSleep"] = job.CurrentSleepTime
	statusContainer["LastExec"] = "never"
	if job.StartedAt != 0 {
		statusContainer["LastExec"] = time.Unix(job.StartedAt, 0)
	}
	statusContainer["LastExit"] = job.ExitCode
	return statusContainer
}

// getStatusNameLocked returns status name - caller must hold at least RLock
func (job *Job) getStatusNameLocked() string {
	switch job.Status {
	case STATUS_SLEEP:
		return "SLEEPING"
	case STATUS_RUNNING:
		return "RUNNING"
	case STATUS_PAUSED:
		return "PAUSED"
	case STATUS_TERMINATED:
		return "TERMINATED"
	default:
		return "UNKNOWN"
	}
}

func (job *Job) getStatusName() string {
	job.mu.RLock()
	defer job.mu.RUnlock()
	return job.getStatusNameLocked()
}

func (job *Job) ExecuteCommand(wg *sync.WaitGroup) {
	defer wg.Done()
	job.Log.Println("Starting Job: " + job.Name)
	rmqc := rabbitmq.CreateClient(
		job.ConnectionConfig.Endpoint,
		job.ConnectionConfig.Username,
		job.ConnectionConfig.Password,
		job.TestMode,
	)
	runningUserId, err := job.returnUserId()
	if err != nil {
		job.Log.Printf("For job: \"%v\" could not recover user \"%v\". Cannot be executed\n", job.Name, job.UserId)
		job.SetStop(true)
	}
	runningUserMainGroup, runningUserGroups, err := job.returnUserGroups()
	if err != nil {
		job.Log.Printf("For job: \"%v\" could not recover groups for user \"%v\". Cannot be executed\n", job.Name, job.UserId)
		job.SetStop(true)
	}
	job.SetCurrentSleepTime(job.GetSleepTime())
LOOP:
	for {
		if job.GetStop() {
			break LOOP
		}
		if !job.checkIfStillActive(job.MainPid) {
			break LOOP
		}
		if job.GetPause() {
			if job.GetStatus() != STATUS_PAUSED {
				job.SetStatus(STATUS_PAUSED)
				job.SetCurrentSleepTime(job.GetSleepTime())
			}
			time.Sleep(1 * time.Second)
			continue
		}
		job.SetStatus(STATUS_SLEEP)
		queueMessages, execute := rmqc.GetMessages(job.ConnectionConfig.Vhost, job.Queue)
		if execute {
			job.SetMessages(queueMessages)
			if job.GetMinMessages() <= queueMessages {
				job.SetStatus(STATUS_RUNNING)
				stringCommand := strings.Fields(job.Command)
				app, minusApp := stringCommand[0], stringCommand[1:]
				commandContext := job.OwnContext
				var cancelCommandContext context.CancelFunc
				maxExecution := job.GetMaxExecution()
				if maxExecution > 0 {
					commandContext, cancelCommandContext = context.WithTimeout(job.OwnContext, time.Duration(maxExecution)*time.Second)
				}
				var cmd *exec.Cmd
				if job.Container != "" {
					dockerArgs := append(job.dockerExecArgs(),
						"-e", "GORMQ_PIDFILE="+job.containerPidFile(), job.Container,
						"sh", "-c", `echo $$ > "$GORMQ_PIDFILE" || exit 1; exec "$@"`, "sh",
					)
					dockerArgs = append(dockerArgs, stringCommand...)
					cmd = exec.CommandContext(commandContext, "docker", dockerArgs...)
				} else {
					cmd = exec.CommandContext(commandContext, app, minusApp...)
				}

				cmd.Cancel = func() error {
					return job.killCommand(cmd)
				}

				cmd.SysProcAttr = &syscall.SysProcAttr{
					Setpgid: true,
				}

				if job.WorkingDir != "" {
					absolutePath, error := filepath.Abs(job.WorkingDir)
					if error != nil {
						job.Log.Printf("For job: \"%v\" the directory \"%v\" does not exists. Cannot be executed\n", job.Name, job.WorkingDir)
						if cancelCommandContext != nil {
							cancelCommandContext()
						}
						break LOOP
					}
					cmd.Dir = absolutePath
				}
				if runningUserId != 0 && runningUserMainGroup != 0 {
					cmd.SysProcAttr.Credential = &syscall.Credential{
						Uid:         runningUserId,
						Gid:         runningUserMainGroup,
						Groups:      runningUserGroups,
						NoSetGroups: false,
					}
				}
				var outWriter, errWriter *lineWriter
				if job.ErrorLogPath != "" {
					outWriter = &lineWriter{job: job}
					errWriter = &lineWriter{job: job}
					cmd.Stdout = outWriter
					cmd.Stderr = errWriter
				}

				cmd.WaitDelay = 5 * time.Second
				job.SetCmdExecutable(cmd)
				startErr := cmd.Start()
				if startErr != nil {
					job.Log.Printf("For job: \"%v\" the command: \"%v\" cannot be executed. Output: %v\n", job.Name, job.Command, startErr)
					if cancelCommandContext != nil {
						cancelCommandContext()
					}
					break LOOP
				}
				now := time.Now()
				job.SetStartedAt(now.Unix())
				job.SetPID(cmd.Process.Pid)
				cmd.Wait()
				job.SetExitCode(cmd.ProcessState.ExitCode())
				if outWriter != nil {
					outWriter.Flush()
					errWriter.Flush()
				}
				if commandContext.Err() == context.DeadlineExceeded {
					var deadlineOutput []string
					job.logOutput(append(deadlineOutput, fmt.Sprintf("Job \"%v\" exceeded max execution time of %v seconds. Process Killed.", job.Name, maxExecution)))
				}

				if cancelCommandContext != nil {
					cancelCommandContext()
				}
				job.SetPID(0)
				job.SetCmdExecutable(nil)
				job.SetCurrentSleepTime(job.GetSleepTime())
			}
		} else {
			var arrayOutput []string
			output := fmt.Sprintf("Can't connect to queue: %v on vhost: %v - Error: %v", job.Queue, job.ConnectionConfig.Vhost, err)
			arrayOutput = append(arrayOutput, output)
			job.logOutput(arrayOutput)
		}
		job.SetStatus(STATUS_SLEEP)
		job.Sleep(job.OwnContext)
		currentSleep := job.GetCurrentSleepTime()
		sleepIncrement := job.GetSleepIncrement()
		maxSleep := job.GetMaxSleep()
		newSleepTime := nextSleepTime(currentSleep, sleepIncrement, maxSleep)
		job.SetCurrentSleepTime(newSleepTime)
	}
	job.SetStatus(STATUS_TERMINATED)
	job.Log.Println("Ending Job: " + job.Name)
}

func (job *Job) logFolder() (string, error) {
	if job.ErrorLogPath != "" {
		logFolder := job.ErrorLogPath + job.Name
		if _, err := os.Stat(logFolder); os.IsNotExist(err) {
			err := os.Mkdir(logFolder, 0760)
			if err != nil {
				job.Log.Println("Error in making log folder")
				job.Log.Println(err)
				return "", err
			}
		}
		return logFolder, nil
	}
	return "", nil
}

func (job *Job) getLogFile(logFolder string) (*os.File, error) {
	now := time.Now()
	dirEntries, err := os.ReadDir(logFolder)
	if err != nil {
		job.Log.Println("Error in reading log folder")
		job.Log.Println(err)
		return nil, err
	}
	files := []string{}
	for _, entry := range dirEntries {
		if !entry.IsDir() {
			files = append(files, entry.Name())
		}
	}
	var logFile *os.File
	if len(files) > 0 {
		filesArray := files
		sort.Slice(filesArray, func(i, j int) bool {
			return filesArray[i] < filesArray[j]
		})
		loggingFileName := filesArray[len(filesArray)-1]
		if job.ErrorLogMaxFiles >= 1 && job.ErrorLogMaxFiles < len(filesArray) {
			err := os.Remove(logFolder + "/" + filesArray[0])
			if err != nil {
				job.Log.Println("Can't remove file")
				job.Log.Println(err)
				return nil, err
			}
		}

		logFile, err = os.OpenFile(logFolder+"/"+loggingFileName, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
		if err != nil || logFile == nil {
			job.Log.Printf("Can't open log file %v\n", logFolder+"/"+loggingFileName)
			return nil, err
		}

		if job.ErrorLogMaxKBSize > 0 {
			logFileStats, err := os.Stat(logFile.Name())
			if err != nil {
				job.Log.Println("Can't get stats of log file")
				return nil, err
			}

			if float64(logFileStats.Size()) >= (job.ErrorLogMaxKBSize * 1024) {
				logFile.Close()
				logName := strconv.FormatInt(now.Unix(), 10) + "_log.txt"
				newLogPath := logFolder + "/" + logName
				logFile, err = os.Create(newLogPath)
				if err != nil {
					job.Log.Println(err)
					return nil, err
				}
			}
		}

	} else {
		logName := strconv.FormatInt(now.Unix(), 10) + "_log.txt"
		newLogPath := logFolder + "/" + logName
		logFile, err = os.Create(newLogPath)
		if err != nil {
			job.Log.Println(err)
			return nil, err
		}
	}

	return logFile, nil
}

func (job *Job) logOutput(output []string) {
	if job.ErrorLogPath != "" {
		now := time.Now()
		formatted := fmt.Sprintf("%d-%02d-%02dT%02d:%02d:%02d",
			now.Year(), now.Month(), now.Day(),
			now.Hour(), now.Minute(), now.Second())
		jointOutput := strings.Join(output, " ")
		if jointOutput == "" {
			return
		}
		logString := "[" + formatted + "] " + jointOutput + "\n"
		logFolder, err := job.logFolder()
		if err != nil {
			return
		}

		var logFile *os.File
		logFile, err = job.getLogFile(logFolder)
		if err != nil {
			job.Log.Println("Error in getting log file")
			job.Log.Println(err)
			return
		}
		defer logFile.Close()

		_, err = logFile.WriteString(logString)
		if err != nil {
			job.Log.Println("Can't log")
			job.Log.Println(err)
			return
		}
		logFile.Sync()
	}
}

func (job *Job) checkIfStillActive(pid int) bool {
	_, err := os.FindProcess(int(pid))
	if err != nil {
		job.Log.Println("Error")
		job.Log.Println(err)
		return false
	}
	return true
}

func (job *Job) Sleep(ctx context.Context) error {
	var timer = time.NewTimer(time.Duration(job.GetCurrentSleepTime()) * time.Second)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (job *Job) containerPidFile() string {
	return "/tmp/gormq-" + job.Name + ".pid"
}

func (job *Job) killCommand(cmd *exec.Cmd) error {
	if job.Container != "" {
		script := `p=$(cat "$1" 2>/dev/null) || { exit 0; }
echo "pidfile says $p: $(cat /proc/$p/cmdline 2>/dev/null | tr '\0' ' ')"
kill -TERM "$p" 2>/dev/null || { rm -f "$1"; exit 0; }
i=0
while [ $i -lt 10 ] && kill -0 "$p" 2>/dev/null; do sleep 1; i=$((i+1)); done
if kill -0 "$p" 2>/dev/null; then kill -KILL "$p"; fi
rm -f "$1"`
		args := append(job.dockerExecArgs(), job.Container, "sh", "-c", script, "sh", job.containerPidFile())
		stop := exec.Command("docker", args...)
		out, err := stop.CombinedOutput()
		job.Log.Printf("Job %q: in-container kill output: %s (err: %v)\n", job.Name, strings.TrimSpace(string(out)), err)
	}
	return killProcess(cmd)
}

func (job *Job) Clone(numberItem int) Job {
	newJob := Job{
		Name:              job.Name + "_" + strconv.Itoa(numberItem),
		Groups:            job.Groups,
		SleepTime:         job.SleepTime,
		SleepIncrement:    job.SleepIncrement,
		MaxSleep:          job.MaxSleep,
		MinMessages:       job.MinMessages,
		WorkingDir:        job.WorkingDir,
		UserId:            job.UserId,
		Command:           job.Command,
		Spawn:             1,
		ConnectionName:    job.ConnectionName,
		Queue:             job.Queue,
		ErrorLogPath:      job.ErrorLogPath,
		ErrorLogMaxKBSize: job.ErrorLogMaxKBSize,
		ErrorLogMaxFiles:  job.ErrorLogMaxFiles,
		MaxExecution:      job.MaxExecution,
		Container:         job.Container,
		ContainerUser:     job.ContainerUser,
		// mu is zero-initialized automatically (new mutex)
	}

	return newJob
}

func (job *Job) returnUserId() (uint32, error) {
	var runningUserId uint64 = 0
	if job.UserId != "" {
		findUserCommand := exec.Command("id", "-u", job.UserId)
		output, err := findUserCommand.Output()
		if err != nil {
			return 0, err
		}
		runningUserId, err = strconv.ParseUint(strings.TrimSpace(string(output)), 10, 32)
		if err != nil {
			return 0, err
		}
	}
	return uint32(runningUserId), nil
}

func (job *Job) returnUserGroups() (uint32, []uint32, error) {
	var groups = []uint32{}
	if job.UserId != "" {
		findUserGroups := exec.Command("id", "-G", job.UserId)
		output, err := findUserGroups.Output()
		if err != nil {
			return 0, []uint32{}, err
		}
		returnedGroups := strings.Fields(strings.TrimSpace(string(output)))
		if len(returnedGroups) <= 0 {
			return 0, []uint32{}, err
		}
		for _, value := range returnedGroups {
			convertedValue, err := strconv.ParseUint(value, 10, 32)
			if err != nil {
				return 0, []uint32{}, err
			}
			groups = append(groups, uint32(convertedValue))
		}
	}
	if len(groups) > 0 {
		return groups[0], groups, nil
	}
	return 0, groups, nil
}

func (job *Job) UpdateProperties(properties []string) error {
	if len(properties) < 2 {
		return errors.New("updateProperties requires at least 2 arguments: property name and value")
	}
	propertyToUpdate := properties[0]
	switch propertyToUpdate {
	case "min_messages":
		newMinMessages, err := strconv.Atoi(properties[1])
		if err != nil {
			return err
		}
		if newMinMessages < 0 {
			return errors.New("You cannot set a negative value")
		}
		job.SetMinMessages(newMinMessages)
	case "sleep_time":
		newSleepTime, err := strconv.Atoi(properties[1])
		if err != nil {
			return err
		}
		if newSleepTime < 0 {
			return errors.New("You cannot set a negative value")
		}
		job.SetSleepTime(newSleepTime)
	case "sleep_increment":
		newSleepIncrement, err := strconv.Atoi(properties[1])
		if err != nil {
			return err
		}
		if newSleepIncrement < 0 {
			return errors.New("You cannot set a negative value")
		}
		job.SetSleepIncrement(newSleepIncrement)
	case "max_sleep":
		newMaxSleep, err := strconv.Atoi(properties[1])
		if err != nil {
			return err
		}
		if newMaxSleep < 0 {
			return errors.New("You cannot set a negative value")
		}
		job.SetMaxSleep(newMaxSleep)
	case "spawn":
		newSpawn, err := strconv.Atoi(properties[1])
		if err != nil {
			return err
		}
		if newSpawn <= 0 {
			return errors.New("You cannot set a negative value or 0")
		}
		job.SetSpawn(newSpawn)
	case "max_execution":
		newMaxExecution, err := strconv.Atoi(properties[1])
		if err != nil {
			return err
		}
		if newMaxExecution < 0 {
			return errors.New("You cannot set a negative value")
		}
		job.SetMaxExecution(int64(newMaxExecution))
	default:
		return errors.New("Property not supported. The supported properties are: min_messages | sleep_time | sleep_increment | max_sleep | max_execution | spawn")
	}
	return nil
}

type lineWriter struct {
	job *Job
	buf []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		if line := strings.TrimRight(string(w.buf[:i]), "\r"); line != "" {
			w.job.logLine(line)
		}
		w.buf = w.buf[i+1:]
	}

	if len(w.buf) > 64*1024 {
		w.job.logLine(string(w.buf))
		w.buf = w.buf[:0]
	}
	return len(p), nil
}

func (w *lineWriter) Flush() {
	if len(w.buf) > 0 {
		w.job.logLine(string(w.buf))
		w.buf = nil
	}
}

func (job *Job) logLine(line string) {
	job.logMu.Lock()
	defer job.logMu.Unlock()
	job.logOutput([]string{line})
}

func (job *Job) dockerExecArgs() []string {
	args := []string{"exec"}
	if job.ContainerUser != "" {
		args = append(args, "-u", job.ContainerUser)
	}
	return args
}

func nextSleepTime(current, increment, maxSleep int) int {
	next := current + increment
	if maxSleep > 0 && next > maxSleep {
		next = maxSleep
	}
	return next
}

