output "public_ip" {
  value = aws_eip.pushpad.public_ip
}

output "ssh_command" {
  value = "ssh ec2-user@${aws_eip.pushpad.public_ip}"
}

output "application_url" {
  value = "http://${aws_eip.pushpad.public_ip}"
}
