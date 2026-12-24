variable "aws_region" {
  type        = string
  description = "AWS region for the staging host."
  default     = "ap-south-1"
}

variable "environment" {
  type    = string
  default = "staging"
}

variable "project_repository_url" {
  type        = string
  description = "Public Git URL containing the Pushpad Compose deployment."
  default     = "https://github.com/Sohampatil00/Pushpad.git"
}

variable "instance_type" {
  type    = string
  default = "t3.small"
}

variable "admin_cidr" {
  type        = string
  description = "CIDR allowed to SSH to the staging instance. Use your IP/32."
  sensitive   = false
}

variable "ssh_key_name" {
  type        = string
  description = "Existing EC2 key pair name."
}

variable "app_domain" {
  type        = string
  description = "Base domain for Pushpad routing."
  default     = "pushpad.example.com"
}

variable "enable_rds" {
  type        = bool
  description = "Create an RDS PostgreSQL instance for staging. This adds ongoing AWS cost."
  default     = false
}

variable "db_instance_class" {
  type        = string
  description = "RDS instance class when enable_rds is true."
  default     = "db.t4g.micro"
}

variable "ecr_repository_name" {
  type        = string
  description = "ECR repository for Pushpad images."
  default     = "pushpad"
}

variable "enable_secret_rotation" {
  type        = bool
  description = "Enable 30-day Secrets Manager rotation using the supplied rotation Lambda."
  default     = false
}

variable "rotation_lambda_arn" {
  type        = string
  description = "Secrets Manager rotation Lambda ARN. Required when enable_secret_rotation is true."
  default     = ""
}
