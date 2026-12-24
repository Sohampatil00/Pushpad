output "public_ip" {
  value = aws_eip.pushpad.public_ip
}

output "ssh_command" {
  value = "ssh ec2-user@${aws_eip.pushpad.public_ip}"
}

output "application_url" {
  value = "http://${aws_eip.pushpad.public_ip}"
}

output "ecr_repository_url" {
  value = aws_ecr_repository.pushpad.repository_url
}

output "rds_endpoint" {
  value = var.enable_rds ? aws_db_instance.pushpad[0].address : null
}

output "rds_database_url" {
  value     = var.enable_rds ? "postgres://pushpad:<password>@${aws_db_instance.pushpad[0].address}:5432/pushpad?sslmode=require" : null
  sensitive = true
}
