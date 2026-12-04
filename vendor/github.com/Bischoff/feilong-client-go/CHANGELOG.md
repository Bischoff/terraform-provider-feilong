## 0.1.8 - 2026-12-04

(no changes, technical release)


## 0.1.7 - 2026-12-04

BUGS:
 * use booleans properly in the example snippets
 * fix FilesizeInBytes field in file import output
 * GetHostPCIFunctionList() returns a list

FEATURES:
 * add ConfigureGuestNetworkInterfaceIP()
 * add GetHostEvents()
 * add RenameGuest()


## 0.1.6 - 2026-11-01

BUGS:
 * Feilong documentation has moved
 * parameter ZCCUserId instead of ZCCUserID
 * parameter Comments instead of CommentsList

BREAKING FEILONG API CHANGES:
 * rename "md5sum" parameter to "checksum"
 * GetHostDiskPoolVolumeNames() outputs several pools

FEATURES:
 * new parameters for CreateGuest()
 * add GetHostPCIFunctionList()


## 0.1.5 - 2026-01-09

BUGS:
 * booleans did not alsways get marshalled into json

FEATURES:
 * add parameter to CreateGuestNetworkInterface()


## 0.1.4 - 2025-11-28

FEATURES:
 * add GetGuestOSInfo() and GetGuestOnlineCPUNum()


## 0.1.3 - 2025-11-28

BUGS:
 * fix AttachGuestVolume() and DetachGestVolume()

FEATURES:
 * add method to get vswitch info
 * add snippets to stop, start and reboot guest
 * support FCP templates functions


## 0.1.2 - 2024-07-16

BUGS:
 * rename a misnamed snippet

FEATURES:
 * support new function to query SMAPI


## 0.1.1 - 2024-02-18

BUGS:
 * fix guest stats structure name

FEATURES:
 * add new function to query minidisks


## 0.1.0 - 2023-12-31

FEATURES:
 * last initial functions
 * last initial examples


## 0.0.5 - 2023-12-24

FEATURES:
 * first documentation
 * remove support for several transport files
 * more functions
 * more examples


## 0.0.4 - 2023-12-16

FEATURES:
 * support authentication tokens
 * support HTTPS
 * more functions
 * more examples


## 0.0.3 - 2023-12-11

FEATURES:
 * more functions
 * more examples


## 0.0.2 - 2023-12-02

FEATURES:
 * more functions
 * more examples


## 0.0.1 - 2023-11-21

FEATURES:
 * first skeleton for go client library
 * first functions
 * first examples
