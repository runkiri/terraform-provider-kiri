terraform {
  required_providers {
    kiri = {
      source  = "canestack/kiri"
      version = "~> 0.3.0"
    }
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.80"
    }
  }
}

variable "kiri_ami_id" {
  type        = string
  description = "Imported Kiri Linux EBS AMI ID."
}

variable "subnet_id" {
  type = string
}

provider "aws" {
  region = "eu-central-1"
}

provider "kiri" {}

resource "kiri_fleet_token" "aws" {
  label        = "aws-prod"
  labels       = { env = "prod", cloud = "aws" }
  auto_approve = true
  max_uses     = 5
  ttl_secs     = 3600
}

resource "aws_instance" "nodes" {
  count         = 3
  ami           = var.kiri_ami_id
  instance_type = "t4g.medium"
  subnet_id     = var.subnet_id
  user_data     = kiri_fleet_token.aws.user_data

  metadata_options {
    http_endpoint = "enabled"
    http_tokens   = "required" # Kiri Linux natively supports IMDSv2
  }

  tags = {
    Name = "kiri-aws-${count.index + 1}"
  }
}

data "kiri_fleet_machines" "nodes" {
  labels       = { env = "prod", cloud = "aws" }
  wait_for     = 3
  wait_timeout = "5m"
  depends_on   = [aws_instance.nodes]
}

resource "kiri_fleet_cluster" "prod" {
  name           = "prod-aws"
  control_plane  = data.kiri_fleet_machines.nodes.ids
  runtime_engine = "containerd"
  ha_enabled     = true
}

data "kiri_fleet_cluster_kubeconfig" "prod" {
  cluster = kiri_fleet_cluster.prod.name
}

output "k8s_api_host" {
  value = data.kiri_fleet_cluster_kubeconfig.prod.host
}
