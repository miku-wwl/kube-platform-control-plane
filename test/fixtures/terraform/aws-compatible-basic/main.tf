terraform {
  required_version = "= 1.17.2"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "= 6.74.0"
    }
  }

  backend "s3" {}
}

provider "aws" {
  region                      = var.region
  allowed_account_ids         = ["000000000000"]
  skip_credentials_validation = true
  skip_region_validation      = true
  skip_metadata_api_check     = true
  s3_use_path_style           = true

  dynamic "assume_role" {
    for_each = var.execution_role_arn == "" ? [] : [var.execution_role_arn]
    content { role_arn = assume_role.value }
  }

  endpoints {
    s3        = var.s3_endpoint
    s3control = var.s3_endpoint
    sts       = var.sts_endpoint
  }
}

resource "aws_s3_bucket" "lifecycle" {
  bucket        = var.bucket_name
  force_destroy = true
}

output "bucket_name" {
  value = aws_s3_bucket.lifecycle.bucket
}

output "target_discovery" {
  value = {
    provider      = var.target_provider
    accountId     = var.target_account_id
    region        = var.target_region
    clusterName   = var.target_cluster_name
    incarnationId = var.target_incarnation_id
    endpoint      = var.target_endpoint
    authMode      = var.target_auth_mode
    kubeContext   = var.target_cluster_name
  }
}
