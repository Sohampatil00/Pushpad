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
