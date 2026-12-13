package zk

import "fmt"

// Command IDs. Confirmed against pyzk's zk/const.py, the reference
// implementation this protocol layer was written from.
const (
	cmdDBRRQ         uint16 = 7
	cmdUserWRQ       uint16 = 8
	cmdUserTempRRQ   uint16 = 9
	cmdOptionsRRQ    uint16 = 11
	cmdAttLogRRQ     uint16 = 13
	cmdDeleteUser    uint16 = 18
	cmdClearAttLog   uint16 = 15
	cmdGetFreeSizes  uint16 = 50
	cmdGetTime       uint16 = 201
	cmdSetTime       uint16 = 202
	cmdRestart       uint16 = 1004
	cmdConnect       uint16 = 1000
	cmdExit          uint16 = 1001
	cmdEnableDevice  uint16 = 1002
	cmdDisableDevice uint16 = 1003
	cmdRefreshData   uint16 = 1013
	cmdSaveTemplates uint16 = 110
	cmdGetVersion    uint16 = 1100
	cmdAuth          uint16 = 1102
	cmdPrepareData   uint16 = 1500
	cmdData          uint16 = 1501
	cmdFreeData      uint16 = 1502
	cmdAckOK         uint16 = 2000
	cmdAckError      uint16 = 2001
	cmdAckUnauth     uint16 = 2005
)

const (
	PrivilegeUser  uint8 = 0
	PrivilegeAdmin uint8 = 14
)

var commandNames = map[uint16]string{
	cmdDBRRQ:         "CMD_DB_RRQ",
	cmdUserWRQ:       "CMD_USER_WRQ",
	cmdAttLogRRQ:     "CMD_ATTLOG_RRQ",
	cmdDeleteUser:    "CMD_DELETE_USER",
	cmdClearAttLog:   "CMD_CLEAR_ATTLOG",
	cmdGetTime:       "CMD_GET_TIME",
	cmdSetTime:       "CMD_SET_TIME",
	cmdRestart:       "CMD_RESTART",
	cmdSaveTemplates: "CMD_SAVE_USERTEMPS",
	cmdUserTempRRQ:   "CMD_USERTEMP_RRQ",
	cmdOptionsRRQ:    "CMD_OPTIONS_RRQ",
	cmdGetFreeSizes:  "CMD_GET_FREE_SIZES",
	cmdConnect:       "CMD_CONNECT",
	cmdExit:          "CMD_EXIT",
	cmdEnableDevice:  "CMD_ENABLEDEVICE",
	cmdDisableDevice: "CMD_DISABLEDEVICE",
	cmdRefreshData:   "CMD_REFRESHDATA",
	cmdGetVersion:    "CMD_GET_VERSION",
	cmdAuth:          "CMD_AUTH",
	cmdPrepareData:   "CMD_PREPARE_DATA",
	cmdData:          "CMD_DATA",
	cmdFreeData:      "CMD_FREE_DATA",
	cmdAckOK:         "CMD_ACK_OK",
	cmdAckError:      "CMD_ACK_ERROR",
	cmdAckUnauth:     "CMD_ACK_UNAUTH",
}

func commandName(c uint16) string {
	if n, ok := commandNames[c]; ok {
		return n
	}
	return fmt.Sprintf("CMD_0x%04X", c)
}

// replyErr maps a reply code onto the typed errors. ACK_OK, PREPARE_DATA and
// DATA are not errors: the caller decides whether they are expected.
func replyErr(rep packet) error {
	switch rep.cmd {
	case cmdAckOK, cmdPrepareData, cmdData:
		return nil
	case cmdAckUnauth:
		return ErrUnauthorized
	case cmdAckError:
		return fmt.Errorf("%w (code %d)", ErrCommandFailed, rep.cmd)
	default:
		return fmt.Errorf("%w (code %d)", ErrProtocol, rep.cmd)
	}
}
