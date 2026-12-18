package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const serviceName = "AstraVoxServer"

type voiceService struct{ dir string }

func (v voiceService) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	state := svc.Status{State: svc.StartPending, WaitHint: 15000}
	status <- state
	file, err := os.OpenFile(filepath.Join(v.dir, "server.log"), os.O_WRONLY, 0600)
	if err != nil {
		return false, uint32(windows.ERROR_OPEN_FAILED)
	}
	defer file.Close()
	if info, e := file.Stat(); e == nil && info.Size() > 4<<20 {
		_ = file.Truncate(0)
	}
	if _, err = file.Seek(0, 2); err != nil {
		return false, uint32(windows.ERROR_WRITE_FAULT)
	}
	log.SetOutput(file)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	ready := make(chan struct{})
	go func() { done <- run(ctx, v.dir, ready, false) }()
	for {
		select {
		case <-ready:
			ready = nil
			state = svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
			status <- state
		case r := <-requests:
			switch r.Cmd {
			case svc.Interrogate:
				status <- state
			case svc.Stop, svc.Shutdown:
				state = svc.Status{State: svc.StopPending, WaitHint: 10000}
				status <- state
				ready = nil
				cancel()
			}
		case err := <-done:
			if err != nil {
				log.Printf("服务失败 | %v", err)
				return true, 1
			}
			log.Print("已停止")
			return false, 0
		}
	}
}

type controller struct{ *mgr.Service }

// A successful Control/Start can return before the SCM publishes the pending
// state. Only accept the requested state after a command. Zero means a query
// with no outstanding command, where either stable state is acceptable.
func (s controller) waitForState(target svc.State) (svc.State, error) {
	deadline := time.Now().Add(25 * time.Second)
	for {
		st, err := s.Query()
		if err != nil {
			return 0, err
		}
		switch st.State {
		case svc.Running, svc.Stopped:
			if target == 0 || st.State == target {
				return st.State, nil
			}
			if st.State == svc.Stopped && (st.Win32ExitCode != 0 || st.ServiceSpecificExitCode != 0) {
				return 0, fmt.Errorf("服务启动失败，请检查端口、配置和 server.log (Windows %d, service %d)", st.Win32ExitCode, st.ServiceSpecificExitCode)
			}
		case svc.StartPending, svc.StopPending:
		default:
			return 0, fmt.Errorf("无法处理服务状态 %d", st.State)
		}
		if time.Now().After(deadline) {
			return 0, errors.New("等待服务超时，请检查 services.msc 和 server.log")
		}
		time.Sleep(200 * time.Millisecond)
	}
}
func (s controller) running() (bool, error) {
	state, err := s.waitForState(0)
	return state == svc.Running, err
}
func (s controller) setRunning(want bool) error {
	current, err := s.running()
	if err != nil {
		return err
	}
	if current != want {
		target := svc.Stopped
		if want {
			target = svc.Running
			err = s.Start()
		} else {
			_, err = s.Control(svc.Stop)
		}
		if err != nil {
			return err
		}
		if _, err = s.waitForState(target); err != nil {
			return err
		}
	}
	if want {
		fmt.Println(serviceName, "正在运行")
	} else {
		fmt.Println(serviceName, "已停止")
	}
	return nil
}

// Give the service SID access only to these files. Do not grant write access
// to the installation directory, executable, management scripts or config.
func prepareChatDir(exe string) error {
	sid, _, _, err := windows.LookupSID("", `NT SERVICE\`+serviceName)
	if err != nil {
		return err
	}
	dir := filepath.Join(filepath.Dir(exe), "chat-data")
	if err = os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	attr, err := windows.GetFileAttributes(path)
	if err != nil {
		return err
	}
	if attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || attr&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return errors.New("chat-data 必须是普通目录")
	}
	// SQLite needs to create and remove its own rollback journal. The service
	// SID gets modify permission only on this private data directory.
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1301bf;;;" + sid.String() + ")")
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

func prepareFiles(exe string) error {
	if err := prepareChatDir(exe); err != nil {
		return err
	}
	sid, _, _, err := windows.LookupSID("", `NT SERVICE\`+serviceName)
	if err != nil {
		return err
	}
	for _, item := range []struct{ name, access string }{{exe, "FRFX"}, {"server.json", "FR"}, {"invite.txt", "FRFW"}, {"server.log", "FRFW"}} {
		if item.access == "FRFW" {
			f, e := os.OpenFile(item.name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			if e != nil {
				return e
			}
			f.Close()
		}
		info, e := os.Lstat(item.name)
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("不支持的文件类型 %s", item.name)
		}
		sd, e := windows.SecurityDescriptorFromString("D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;" + item.access + ";;;" + sid.String() + ")")
		if e != nil {
			return e
		}
		acl, _, e := sd.DACL()
		if e != nil {
			return e
		}
		if e = windows.SetNamedSecurityInfo(item.name, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); e != nil {
			return fmt.Errorf("%s: %w", item.name, e)
		}
	}
	return nil
}

func manage(path, action string) error {
	if action == "service" {
		return svc.Run(serviceName, voiceService{filepath.Dir(path)})
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("请右键脚本，选择「以管理员身份运行」")
	}
	if action == "upgrade" {
		// upgrade.bat launches an independent copy so the installed EXE can be replaced.
		parent := filepath.Dir(path)
		if !strings.HasPrefix(filepath.Base(parent), ".astravox-update-") {
			return errors.New("请使用 upgrade.bat")
		}
		path = filepath.Join(filepath.Dir(parent), exeName)
		if err := os.Chdir(filepath.Dir(path)); err != nil {
			return err
		}
	}
	if !strings.EqualFold(filepath.Base(path), exeName) {
		return errors.New("请保留文件名 DuoServer.exe")
	}
	// Serialize scripts across desktop and remote sessions.
	lockName, err := windows.UTF16PtrFromString(`Global\AstraVoxServer.Management`)
	if err != nil {
		return err
	}
	lock, err := windows.CreateMutex(nil, false, lockName)
	if lock != 0 {
		defer windows.CloseHandle(lock)
	}
	if err != nil {
		return fmt.Errorf("已有管理任务正在执行或无法获取管理锁: %w", err)
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	service, err := m.OpenService(serviceName)
	missing := errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST)
	if missing && action == "uninstall" {
		fmt.Println("服务未安装")
		return nil
	}
	if missing && action == "install" {
		c, e := setup(".", true)
		if e != nil {
			return e
		}
		if _, _, e = credentials(c); e != nil {
			return e
		}
		service, err = m.CreateService(serviceName, path, mgr.Config{
			DisplayName: "星语 AstraVox 语音服务", Description: "星语双人、四人和五人语音中转服务",
			StartType: mgr.StartAutomatic, ErrorControl: mgr.ErrorNormal,
			ServiceStartName: `NT AUTHORITY\LocalService`, SidType: windows.SERVICE_SID_TYPE_UNRESTRICTED,
			Dependencies: []string{"Tcpip"},
		}, "service")
	}
	if err != nil {
		return fmt.Errorf("请确认已安装服务并使用管理员权限: %w", err)
	}
	defer service.Close()
	s := controller{service}
	cfg, err := s.Config()
	if err != nil {
		return err
	}
	if !strings.EqualFold(cfg.BinaryPathName, syscall.EscapeArg(path)+" service") {
		return errors.New("服务已在其他路径注册，请使用原安装目录的管理脚本")
	}
	switch action {
	case "install":
		if err = prepareFiles(path); err != nil {
			if missing {
				_ = s.Delete()
			}
			return err
		}
		if err = s.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: 5 * time.Second}, {Type: mgr.ServiceRestart, Delay: 30 * time.Second}, {Type: mgr.NoAction}}, 86400); err != nil {
			return err
		}
		if err = s.setRunning(true); err != nil {
			return err
		}
		if _, e := os.Stat(filepath.Join(filepath.Dir(path), "chat-data", "chat.db")); os.IsNotExist(e) {
			if err = s.setRunning(false); err != nil {
				return err
			}
			return s.setRunning(true)
		}
		return nil
	case "start":
		if err = prepareChatDir(path); err != nil {
			return err
		}
		return s.setRunning(true)
	case "stop":
		return s.setRunning(false)
	case "restart":
		if err = prepareChatDir(path); err != nil {
			return err
		}
		if err = s.setRunning(false); err != nil {
			return err
		}
		return s.setRunning(true)
	case "uninstall":
		if err = s.setRunning(false); err != nil {
			return err
		}
		if err = s.Delete(); err == nil {
			fmt.Println("已卸载服务，程序和配置均已保留")
		}
		return err
	case "upgrade":
		return upgrade(s, path)
	default:
		return errors.New("未知操作")
	}
}
