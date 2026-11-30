package cmd

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wujunwei928/parse-video/parser"
	"github.com/wujunwei928/parse-video/utils"
)

const videoConversionTimeout = 10 * time.Minute

type videoAspectRatio struct {
	width  int
	height int
}

var videoAspectRatios = map[string]videoAspectRatio{
	"9:16": {720, 1280},
	"16:9": {1280, 720},
	"1:1":  {720, 720},
	"4:3":  {960, 720},
	"3:4":  {720, 960},
	"4:5":  {864, 1080},
	"5:4":  {1000, 800},
	"2:3":  {800, 1200},
	"3:2":  {1200, 800},
	"21:9": {1680, 720},
}

var videoConversionSlots = make(chan struct{}, 2)

func findFFmpegExecutable() (string, error) {
	if configuredPath := strings.TrimSpace(os.Getenv("PARSE_VIDEO_FFMPEG")); configuredPath != "" {
		if path, err := exec.LookPath(configuredPath); err == nil {
			return path, nil
		}
	}
	if path, err := exec.LookPath("ffmpeg"); err == nil {
		return path, nil
	}
	if runtime.GOOS != "windows" {
		return "", exec.ErrNotFound
	}

	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		return "", exec.ErrNotFound
	}
	wingetRoot := filepath.Join(localAppData, "Microsoft", "WinGet")
	linkPath := filepath.Join(wingetRoot, "Links", "ffmpeg.exe")
	if path, err := exec.LookPath(linkPath); err == nil {
		return path, nil
	}

	candidates, err := filepath.Glob(filepath.Join(wingetRoot, "Packages", "*", "*", "bin", "ffmpeg.exe"))
	if err != nil {
		return "", err
	}
	sort.Slice(candidates, func(i, j int) bool {
		left, leftErr := os.Stat(candidates[i])
		right, rightErr := os.Stat(candidates[j])
		if leftErr == nil && rightErr == nil && !left.ModTime().Equal(right.ModTime()) {
			return left.ModTime().After(right.ModTime())
		}
		return candidates[i] < candidates[j]
	})
	for _, candidate := range candidates {
		if path, err := exec.LookPath(candidate); err == nil {
			return path, nil
		}
	}
	return "", exec.ErrNotFound
}

func v1VideoConvertHandler(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBatchFormBodyBytes)
	if err := c.Request.ParseForm(); err != nil {
		if sendBatchRequestTooLarge(c, err) {
			return
		}
		sendError(c, http.StatusBadRequest, ErrUnsupportedURL, "视频转换请求格式无效")
		return
	}
	shareText := strings.TrimSpace(c.Request.PostForm.Get("share_text"))
	ratio := c.Request.PostForm.Get("ratio")
	dimensions, supportedRatio := videoAspectRatios[ratio]
	if shareText == "" || len(shareText) > maxBatchInputBytes || !supportedRatio {
		sendError(c, http.StatusBadRequest, ErrUnsupportedURL, "请提供有效的分享链接和目标画幅比例")
		return
	}
	shareURL, err := utils.RegexpMatchUrlFromString(shareText)
	if err != nil || !parser.IsSupportedShareURL(shareURL) {
		sendError(c, http.StatusBadRequest, ErrUnsupportedURL, "无法识别支持的视频分享链接")
		return
	}

	ffmpegPath, err := findFFmpegExecutable()
	if err != nil {
		sendError(c, http.StatusServiceUnavailable, ErrConversionUnavailable, "服务器尚未安装 FFmpeg，暂时无法转换视频")
		return
	}

	select {
	case videoConversionSlots <- struct{}{}:
		defer func() { <-videoConversionSlots }()
	default:
		sendError(c, http.StatusServiceUnavailable, ErrConversionUnavailable, "视频转换任务繁忙，请稍后重试")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), videoConversionTimeout)
	defer cancel()
	info, err := parseVideoShareURL(ctx, shareText)
	if err != nil {
		status, code := classifyParseError(err)
		sendError(c, status, code, parseErrorMessage(err))
		return
	}
	if info == nil || info.VideoUrl == "" {
		sendError(c, http.StatusUnprocessableEntity, ErrConversionFailed, "该分享链接没有可转换的视频")
		return
	}

	original, cleanupOriginal, err := downloadBatchVideo(ctx, info.VideoUrl)
	if err != nil {
		sendError(c, http.StatusBadGateway, ErrDownloadFailed, "视频源暂时无法下载，请重新解析后重试")
		return
	}
	defer cleanupOriginal()
	if err := original.Close(); err != nil {
		sendError(c, http.StatusInternalServerError, ErrConversionFailed, "保存原视频时发生错误")
		return
	}

	converted, err := os.CreateTemp("", "parse-video-converted-*.mp4")
	if err != nil {
		sendError(c, http.StatusInternalServerError, ErrConversionFailed, "创建转换文件失败")
		return
	}
	convertedPath := converted.Name()
	defer os.Remove(convertedPath)
	if err := converted.Close(); err != nil {
		sendError(c, http.StatusInternalServerError, ErrConversionFailed, "创建转换文件失败")
		return
	}

	filter := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease:force_divisible_by=2,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1", dimensions.width, dimensions.height, dimensions.width, dimensions.height)
	command := exec.CommandContext(ctx, ffmpegPath,
		"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-i", original.Name(),
		"-map", "0:v:0", "-map", "0:a?",
		"-vf", filter,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart",
		convertedPath,
	)
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			sendError(c, http.StatusGatewayTimeout, ErrConversionFailed, "视频转换超时，请稍后重试")
		} else {
			sendError(c, http.StatusUnprocessableEntity, ErrConversionFailed, "视频转换失败，请确认视频可以正常播放")
		}
		return
	}
	fileInfo, err := os.Stat(convertedPath)
	if err != nil || fileInfo.Size() == 0 {
		sendError(c, http.StatusInternalServerError, ErrConversionFailed, "视频转换未生成有效文件")
		return
	}

	filename := sanitizeFilename(info.Title) + "_" + strings.ReplaceAll(ratio, ":", "-") + ".mp4"
	c.Header("Content-Type", "video/mp4")
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.FileAttachment(convertedPath, filename)
}
