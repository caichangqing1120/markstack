package imagehost

import "strings"

// S3 presets fill protocol settings only. Bucket names, public domains and
// credentials still belong to the user's account; a preset is not a live
// provider-compatibility claim.
func ApplyS3Preset(cfg S3Config, preset string) (S3Config, error) {
	cfg.PublicBaseURL = ""
	switch preset {
	case "aws":
		if cfg.Region == "" || cfg.Region == "auto" {
			cfg.Region = "us-east-1"
		}
		cfg.Endpoint = "https://s3." + cfg.Region + ".amazonaws.com"
		cfg.PathStyle = false
	case "r2":
		cfg.Endpoint = "https://account-id.r2.cloudflarestorage.com"
		cfg.Region = "auto"
		cfg.PathStyle = true
	case "oss":
		cfg.Endpoint = "https://oss-cn-hangzhou.aliyuncs.com"
		cfg.Region = "cn-hangzhou"
		cfg.PathStyle = false
	case "cos":
		cfg.Endpoint = "https://cos.ap-guangzhou.myqcloud.com"
		cfg.Region = "ap-guangzhou"
		cfg.PathStyle = false
	case "minio":
		if cfg.Endpoint == "" || strings.Contains(cfg.Endpoint, "amazonaws.com") || strings.Contains(cfg.Endpoint, "cloudflarestorage.com") || strings.Contains(cfg.Endpoint, "aliyuncs.com") || strings.Contains(cfg.Endpoint, "myqcloud.com") {
			cfg.Endpoint = "https://minio.example.com"
		}
		cfg.Region = "us-east-1"
		cfg.PathStyle = true
	default:
		return cfg, configError("unknown S3 preset")
	}
	return cfg, nil
}
