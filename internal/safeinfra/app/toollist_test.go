package app_test

import "slices"

var (
	gcpReadTools = []string{"gcp_list_instances", "gcp_get_instance", "gcp_list_buckets", "gcp_get_bucket", "gcp_list_sql_instances",
		"gcp_get_sql_instance", "gcp_list_networks", "gcp_get_network", "gcp_list_firewalls", "gcp_get_firewall", "gcp_list_subnets", "gcp_get_subnet"}
	awsTagTools        = []string{"aws_tag_ec2_instance", "aws_tag_s3_bucket", "aws_tag_rds_instance", "aws_tag_vpc", "aws_tag_subnet", "aws_tag_security_group"}
	startTools         = []string{"aws_start_ec2_instance"}
	addedCriticalTools = []string{"aws_stop_ec2_instance", "gcp_stop_instance", "gcp_delete_instance", "gcp_delete_bucket",
		"gcp_delete_sql_instance", "gcp_delete_firewall"}
)

// addedTools are the tools added after the first 16 (readTools and criticalTools).
func addedTools() []string {
	out := slices.Clone(gcpReadTools)
	out = append(out, awsTagTools...)
	out = append(out, startTools...)
	return append(out, addedCriticalTools...)
}
