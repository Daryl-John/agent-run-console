# AWS infrastructure for the public demo (roadmap step 4).
# Scaffold only: providers and variables are set; resources come next.
#
# Planned resources:
#   - VPC with two public and two private subnets
#   - ECS cluster + Fargate service for the API (one small task)
#   - RDS Postgres (smallest instance) in the private subnets
#   - S3 bucket + CloudFront distribution for the UI
#   - ECR repository for the API image
#   - Secrets Manager entries for model API keys
#
# Bring it up and down with `terraform apply` and `terraform destroy`
# so it only costs money while you are demoing.

terraform {
  required_version = ">= 1.6"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
  }
}

provider "aws" {
  region = var.region
  default_tags {
    tags = {
      Project = "agent-run-console"
      Env     = var.env
    }
  }
}
