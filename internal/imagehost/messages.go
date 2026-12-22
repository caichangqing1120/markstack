package imagehost

import (
	"errors"
	"strconv"

	"markstack/internal/secrets"
)

var (
	ErrHeaders     = errors.New("custom headers must be a JSON object with string values")
	ErrComposition = errors.New("finish composing text first")
)

func ErrorText(local func(string, string) string, err error) string {
	if message := secrets.FailureText(local, err); message != "" {
		return message
	}
	var status StatusError
	switch {
	case errors.As(err, &status):
		return local("上传服务器拒绝请求：HTTP ", "Upload server rejected request: HTTP ") + strconv.Itoa(int(status))
	case errors.Is(err, ErrTimeout):
		return local("上传超时，请检查网络", "Upload timed out; check your connection")
	case errors.Is(err, ErrNetwork):
		return local("无法连接上传服务，请检查地址和网络", "Couldn't connect to the upload server; check the endpoint and network")
	case errors.Is(err, ErrUnsafeURL), errors.Is(err, ErrResponse):
		return local("上传服务未返回安全链接，请检查响应和 JSON 路径", "No safe URL returned; check the server response and JSON path")
	case errors.Is(err, ErrConfig):
		return local("图片上传配置无效，请检查地址、参数和凭证", "Invalid image upload settings; check the endpoint, options and credentials")
	case errors.Is(err, ErrHeaders):
		return local("请求头必须为值全为字符串的 JSON 对象", "Headers must be a JSON object with string values")
	case errors.Is(err, ErrComposition):
		return local("请先完成输入法组合", "Finish composing text first")
	case errors.Is(err, ErrLocalAuthorization):
		return local("请先选择并授权自定义图片文件夹", "Select and authorize the custom image directory first")
	case errors.Is(err, ErrUnsafeStore):
		return local("图片上传配置路径或权限不安全", "Image upload settings path or permissions are unsafe")
	case errors.Is(err, ErrCorruptStore):
		return local("图片上传配置无效或过大，未覆盖原文件", "Image upload settings are invalid or too large; original file kept")
	case errors.Is(err, ErrReadStore), errors.Is(err, ErrWriteStore):
		return local("无法读取或保存私有图片上传配置", "Couldn't read or save private image upload settings")
	default:
		return local("上传失败，请检查图片上传配置", "Upload failed; check image upload settings")
	}
}
