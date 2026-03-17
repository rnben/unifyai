# unifyai

中立的多提供商 API 聚合网关，统一提供 Anthropic 和 OpenAI 风格的 API 接口。

## 功能

- **双 API 风格** - 同时暴露 Anthropic (`/v1/messages`) 和 OpenAI (`/v1/chat/completions`) 格式
- **多提供商聚合** - 连接 Anthropic、OpenAI 及其他兼容 API
- **自动格式转换** - 请求自动在 Anthropic 和 OpenAI 格式之间转换
- **模型路由** - 将模型名映射到不同的提供商
- **交互式 TUI** - 终端界面管理提供商、模型和日志
- **内置聊天** - 直接在 TUI 中与配置的模型对话
- **模型发现** - 从提供商 API 拉取可用模型列表

## 安装

### 从 Release 下载

前往 [Releases](../../releases) 页面下载对应平台的预编译版本。

支持平台：Linux (amd64/arm64), Windows (amd64), macOS (amd64/arm64)

### 从源码编译

```bash
go build -o unifyai .
```

## 使用

### 交互模式 (TUI)

```bash
./unifyai
```

### 无头模式 (仅代理)

```bash
./unifyai --headless
```

## API 端点

代理同时暴露两种风格的 API：

### OpenAI 风格 (`/v1`)

```
POST http://localhost:8080/v1/chat/completions
GET  http://localhost:8080/v1/models
```

适用于 OpenAI SDK 或任何兼容 OpenAI 格式的客户端。

### Anthropic 风格 (`/anthropic`)

```
POST http://localhost:8080/anthropic/v1/messages
```

适用于 Anthropic SDK / Claude Code 等使用 Anthropic 格式的客户端。

无论你使用哪种风格的请求，代理都会自动转换格式并路由到正确的提供商。

## TUI 快捷键

### 主界面 (提供商列表)

| 按键 | 功能 |
|------|------|
| `a` | 添加提供商 |
| `e` | 编辑选中的提供商 |
| `d` | 删除选中的提供商 |
| `m` | 管理模型映射 |
| `c` | 进入聊天 |
| `l` | 查看请求日志 |
| `s` | 启动/停止代理 |
| `q` | 退出 |

### 聊天界面

| 按键 | 功能 |
|------|------|
| `Enter` | 发送消息 |
| `PgUp/PgDn` | 滚动聊天记录 |
| `Home/End` | 跳到顶部/底部 |
| `/` | 搜索命令 |
| `Esc` | 返回 |

### 聊天命令

| 命令 | 功能 |
|------|------|
| `/model` | 切换模型 |
| `/models` | 浏览所有模型 (可搜索) |
| `/help` | 显示帮助 |

### 模型映射

| 按键 | 功能 |
|------|------|
| `a` | 手动添加映射 |
| `f` | 从 API 拉取模型 |
| `d` | 删除映射 |
| `Space` | 多选模型 (拉取模式) |
| `/` | 搜索过滤 |

## 配置

配置文件位于 `~/.unifyai/config.json`：

```json
{
  "proxy_port": 8080,
  "providers": [
    {
      "id": "uuid",
      "name": "Anthropic",
      "base_url": "https://api.anthropic.com",
      "api_key": "sk-ant-...",
      "format": "anthropic",
      "enabled": true
    },
    {
      "id": "uuid",
      "name": "DeepSeek",
      "base_url": "https://api.deepseek.com/v1",
      "api_key": "sk-...",
      "format": "openai",
      "enabled": true
    }
  ],
  "model_mappings": [
    {
      "model_name": "claude-sonnet-4-6-20250514",
      "provider_id": "uuid"
    }
  ]
}
```

### 提供商格式

- `anthropic` - 原生 Anthropic API 格式
- `openai` - OpenAI 兼容格式

## 使用示例

### 使用 Anthropic SDK

```python
import anthropic

client = anthropic.Anthropic(
    base_url="http://localhost:8080/anthropic",
    api_key="dummy"
)

response = client.messages.create(
    model="claude-sonnet-4-6-20250514",
    max_tokens=1024,
    messages=[{"role": "user", "content": "Hello"}]
)
```

### 使用 OpenAI SDK

```python
from openai import OpenAI

client = OpenAI(
    base_url="http://localhost:8080/v1",
    api_key="dummy"
)

response = client.chat.completions.create(
    model="claude-sonnet-4-6-20250514",
    messages=[{"role": "user", "content": "Hello"}]
)
```

## 项目结构

```
unifyai/
├── main.go                    # 入口
├── internal/
│   ├── config/                # 配置读写
│   ├── model/                 # 数据模型
│   ├── proxy/                 # 代理服务器和处理器
│   ├── translate/             # API 格式转换
│   └── tui/                   # 终端界面
└── go.mod
```
