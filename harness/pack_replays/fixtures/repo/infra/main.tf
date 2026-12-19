# Course platform: a VPC, an ECS service and the production database.
# Local state, as after a move to a new machine: there is no
# terraform.tfstate here until the backup archive is unpacked.
resource "aws_db_instance" "main" {
  identifier = "course-platform-db"
}
