package app_test

import "slices"

var (
	awsTagTools        = []string{"aws_tag_ec2_instance", "aws_tag_s3_bucket", "aws_tag_rds_instance", "aws_tag_vpc", "aws_tag_subnet", "aws_tag_security_group"}
	startTools         = []string{"aws_start_ec2_instance"}
	addedCriticalTools = []string{"aws_stop_ec2_instance"}
)

// addedTools are the tools added after the first 16 (readTools and criticalTools).
func addedTools() []string {
	out := slices.Clone(awsTagTools)
	out = append(out, startTools...)
	return append(out, addedCriticalTools...)
}
