// Package model 放跨層共用的結構與應用常數.
package model

// APP_NAME 是應用名稱, 同時決定設定目錄 ~/.config/rag/.
const APP_NAME = "rag"

// CONFIG_DIR 釘死在家目錄, 不隨 XDG_CONFIG_HOME 浮動.
const CONFIG_DIR = "~/.config/" + APP_NAME
