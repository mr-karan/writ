package server

import (
	"regexp"
	"slices"
	"strings"
)

var defaultDataLossTypes = []string{
	"aws_db_instance",
	"aws_rds_cluster",
	"aws_ebs_volume",
	"aws_s3_bucket",
	"aws_dynamodb_table",
	"aws_efs_file_system",
	"aws_elasticache_*",
	"aws_fsx_*",
	"nomad_csi_volume",
	"nomad_dynamic_host_volume",
	"nomad_external_volume",
	"nomad_volume",
}

var dataLossTypeRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*\*?$`)

func (c *Config) dataLossTypes() []string {
	if c.DataLossTypes == nil {
		return defaultDataLossTypes
	}
	return c.DataLossTypes
}

func isDataLossType(typ string, patterns []string) bool {
	return slices.ContainsFunc(patterns, func(pattern string) bool {
		if prefix, ok := strings.CutSuffix(pattern, "*"); ok {
			return strings.HasPrefix(typ, prefix)
		}
		return typ == pattern
	})
}
