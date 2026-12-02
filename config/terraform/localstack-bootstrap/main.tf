terraform {
  required_version = "= 1.17.2"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "= 6.74.0"
    }
  }
}

variable "endpoint" {
  type        = string
  description = "Host route to the externally managed LocalStack gateway."
  validation {
    condition     = can(regex("^http://(127\\.0\\.0\\.1|localhost):[0-9]+$", var.endpoint))
    error_message = "The bootstrap endpoint must be an explicit HTTP loopback route."
  }
}

variable "artifact_bucket" {
  type        = string
  description = "Unique KPCP bucket name for this installation's execution evidence."
}

variable "state_bucket" {
  type        = string
  default     = ""
  description = "Unique KPCP bucket name for Terraform state and native S3 lockfiles."
}

provider "aws" {
  region                      = "us-east-1"
  access_key                  = "000000000000"
  secret_key                  = "test"
  allowed_account_ids         = ["000000000000"]
  skip_credentials_validation = true
  skip_region_validation      = true
  skip_metadata_api_check     = true
  s3_use_path_style           = true

  endpoints {
    s3        = var.endpoint
    s3control = "http://localhost.localstack.cloud:${split(":", var.endpoint)[2]}"
    sts       = var.endpoint
    iam       = var.endpoint
  }
}

locals {
  buckets = merge(
    { artifact = var.artifact_bucket },
    var.state_bucket == "" ? {} : { state = var.state_bucket }
  )
}

resource "aws_s3_bucket" "storage" {
  for_each = local.buckets

  bucket = each.value

  tags = {
    Project = "kube-platform-control-plane"
    Purpose = each.key
  }
}
